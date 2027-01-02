// Package controllers provides this package.
package controllers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
	"github.com/iota-uz/iota-sdk/pkg/constants"
	"github.com/iota-uz/iota-sdk/pkg/di"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	octoapi "github.com/iota-uz/octo"
	octoauth "github.com/iota-uz/octo/auth"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/sirupsen/logrus"
)

const (
	// HTTP error messages
	errMsgInvalidJSON         = "invalid JSON"
	errMsgInternalServerError = "Internal Server Error"
	errMsgInvalidDetailsType  = "invalid details type"
	errMsgTransactionNotFound = "transaction not found or ambiguous"
)

type OctoController struct {
	billingService *services.BillingService
	octo           paymentsconfig.OctoConfig
	basePath       string
	logTransport   *middleware.LogTransport
}

func NewOctoController(
	billingService *services.BillingService,
	octo paymentsconfig.OctoConfig,
	basePath string,
	logTransport *middleware.LogTransport,
) application.Controller {
	return &OctoController{
		billingService: billingService,
		octo:           octo,
		basePath:       basePath,
		logTransport:   logTransport,
	}
}

func (c *OctoController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.HandleFunc("", di.H(c.Handle)).Methods(http.MethodPost)
}

func (c *OctoController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("billing.octo", 0, application.Route("", c.basePath))
}

func (c *OctoController) Handle(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
) {
	logger.Info("Octo notification received")

	// Parse and validate notification
	notification, err := c.parseNotification(r, logger)
	if err != nil {
		http.Error(w, errMsgInvalidJSON, http.StatusBadRequest)
		return
	}

	// Find the payment the notification names and verify the notification with the hash of the shop that
	// payment is bound to — not the environment's or the company's newer shop. An invalid signature gets
	// the same answer as an unknown payment, so an unauthenticated caller cannot tell whether its
	// identifiers name one; only a credentials outage is a server error (Octo retries).
	entity, status := c.authenticate(r.Context(), &notification, logger)
	if entity == nil {
		if status == http.StatusInternalServerError {
			http.Error(w, errMsgInternalServerError, status)
			return
		}
		http.Error(w, errMsgTransactionNotFound, status)
		return
	}

	// Update transaction from notification
	entity, err = c.updateTransactionFromNotification(r.Context(), entity, &notification, logger)
	if err != nil {
		logger.WithError(err).Error("Failed to update transaction from notification")

		// Mark transaction as failed
		entity = entity.SetStatus(billing.Failed)
		if _, saveErr := c.billingService.Save(r.Context(), entity); saveErr != nil {
			logger.WithError(saveErr).Error("Failed to save failed transaction status")
		}

		// Send cancel response to Octo
		if respErr := c.sendCallbackResponse(w, entity, logger); respErr != nil {
			logger.WithError(respErr).Error("Failed to send cancel response to Octo")
		}
		return
	}

	// Handle callback for pending transactions
	entity, err = c.handleCallback(r.Context(), entity, &notification, logger)
	if err != nil {
		logger.WithError(err).Error("Failed to handle callback")

		// Mark transaction as failed
		entity = entity.SetStatus(billing.Failed)
		if _, saveErr := c.billingService.Save(r.Context(), entity); saveErr != nil {
			logger.WithError(saveErr).Error("Failed to save failed transaction status")
		}

		// Send cancel response to Octo
		if respErr := c.sendCallbackResponse(w, entity, logger); respErr != nil {
			logger.WithError(respErr).Error("Failed to send cancel response to Octo")
		}
		return
	}

	// Send response to Octo
	if err := c.sendCallbackResponse(w, entity, logger); err != nil {
		logger.WithError(err).Error("Failed to write Octo callback response")
		return
	}

	// After responding with capture, check the status to get the final result
	// This handles the case where Octo doesn't send the Succeeded notification
	// Run in background goroutine so the HTTP response returns immediately
	if notification.Status == octoapi.WaitingForCaptureStatus && entity.Status() == billing.Pending {
		// Extract context values needed for background processing
		pool, _ := composables.UsePool(r.Context())
		tenantID, _ := composables.UseTenantID(r.Context())

		go c.checkAndUpdateStatusAsync(pool, tenantID, entity, notification, logger)
	}
}

// parseNotification decodes and validates the incoming JSON notification
func (c *OctoController) parseNotification(r *http.Request, logger *logrus.Entry) (octoapi.NotificationRequest, error) {
	var notification octoapi.NotificationRequest
	if err := json.NewDecoder(r.Body).Decode(&notification); err != nil {
		logger.WithError(err).Error("Failed to decode Octo notification JSON")
		return notification, err
	}
	return notification, nil
}

// authenticate returns the payment the notification is about, verified with the secret hash of the shop
// that payment is bound to, and otherwise nil with the HTTP status to answer.
//
// A notification names a payment by shop_transaction_id and octo_payment_UUID. A payment claimed before
// its prepare call whose result was then lost (BillingService.Create) is stored without the uuid; such
// payments of the shop_transaction_id are candidates too. The signature does not cover
// shop_transaction_id, so a candidate of that kind is recovered only when Octo itself — asked with the
// credentials of the shop the payment is bound to (billing.StatusChecker) — reports the notification's uuid
// for the payment's shop_transaction_id.
func (c *OctoController) authenticate(
	ctx context.Context,
	notification *octoapi.NotificationRequest,
	logger *logrus.Entry,
) (billing.Transaction, int) {
	candidates, err := c.billingService.GetByDetailsFields(ctx, billing.Octo, []billing.DetailsFieldFilter{
		{Path: []string{"shop_transaction_id"}, Operator: billing.OpEqual, Value: notification.ShopTransactionId},
		{Path: []string{"octo_payment_uuid"}, Operator: billing.OpEqual, Value: notification.OctoPaymentUUID},
	})
	recovering := false
	if err == nil && len(candidates) == 0 {
		candidates, err = c.lostPrepares(ctx, notification.ShopTransactionId)
		recovering = true
	}
	if err != nil {
		logger.WithError(err).WithField("shop_transaction_id", notification.ShopTransactionId).Error("Failed to get transaction")
		return nil, http.StatusInternalServerError
	}

	var (
		matched     []billing.Transaction
		unavailable bool
	)
	for _, candidate := range candidates {
		creds, err := c.billingService.Credentials().ForTransaction(ctx, candidate)
		if errors.Is(err, billing.ErrCredentialsUnavailable) {
			unavailable = true
			logger.WithError(err).WithField("billing_transaction_id", candidate.ID()).Error("Octo credentials of the transaction cannot be resolved")
			continue
		}
		if err != nil {
			logger.WithError(err).WithField("billing_transaction_id", candidate.ID()).Warn("Octo transaction has no merchant credentials")
			continue
		}
		if creds.Octo.SecretHash != "" && octoauth.ValidateSignature(
			notification.Signature,
			creds.Octo.SecretHash,
			notification.OctoPaymentUUID,
			notification.Status,
		) {
			matched = append(matched, candidate)
		}
	}
	switch {
	case unavailable:
		return nil, http.StatusInternalServerError
	case len(matched) == 1 && recovering:
		return c.confirmRecovery(ctx, matched[0], notification, logger)
	case len(matched) == 1:
		return matched[0], http.StatusOK
	default:
		logger.WithFields(logrus.Fields{
			"shop_transaction_id": notification.ShopTransactionId,
			"octo_payment_uuid":   notification.OctoPaymentUUID,
			"candidates":          len(candidates),
			"matched":             len(matched),
		}).Error("Octo notification names no payment it is signed for")
		return nil, http.StatusBadRequest
	}
}

// confirmRecovery accepts a payment recovered from a lost prepare only when Octo, asked with the bound
// shop's credentials, reports the notification's uuid for the payment's shop_transaction_id.
func (c *OctoController) confirmRecovery(
	ctx context.Context,
	candidate billing.Transaction,
	notification *octoapi.NotificationRequest,
	logger *logrus.Entry,
) (billing.Transaction, int) {
	fields := logrus.Fields{
		"shop_transaction_id": notification.ShopTransactionId,
		"octo_payment_uuid":   notification.OctoPaymentUUID,
	}
	checker, ok := c.billingService.Provider(billing.Octo).(billing.StatusChecker)
	if !ok {
		logger.WithFields(fields).Error("Octo notification for a lost prepare cannot be confirmed: no status checker")
		return nil, http.StatusBadRequest
	}
	status, err := checker.CheckStatus(ctx, candidate)
	if err != nil {
		logger.WithError(err).WithFields(fields).Error("Octo status check for a lost prepare failed")
		return nil, http.StatusInternalServerError
	}
	octoDetails, _ := candidate.Details().(details.OctoDetails)
	if status == nil || octoDetails == nil ||
		status.ProviderPaymentID != notification.OctoPaymentUUID ||
		status.ShopTransactionID != octoDetails.ShopTransactionID() {
		logger.WithFields(fields).Error("Octo does not hold the notification's payment under this shop_transaction_id")
		return nil, http.StatusBadRequest
	}
	return candidate, http.StatusOK
}

// lostPrepares are the bound payments of shopTransactionID that have no Octo payment uuid yet.
func (c *OctoController) lostPrepares(ctx context.Context, shopTransactionID string) ([]billing.Transaction, error) {
	if shopTransactionID == "" {
		return nil, nil
	}
	rows, err := c.billingService.GetByDetailsFields(ctx, billing.Octo, []billing.DetailsFieldFilter{
		{Path: []string{"shop_transaction_id"}, Operator: billing.OpEqual, Value: shopTransactionID},
	})
	if err != nil {
		return nil, err
	}
	lost := make([]billing.Transaction, 0, len(rows))
	for _, row := range rows {
		if d, ok := row.Details().(details.OctoDetails); ok && d.OctoPaymentUUID() == "" && !row.Merchant().IsZero() {
			lost = append(lost, row)
		}
	}
	return lost, nil
}

// updateTransactionFromNotification updates transaction details and status based on notification
func (c *OctoController) updateTransactionFromNotification(
	ctx context.Context,
	entity billing.Transaction,
	notification *octoapi.NotificationRequest,
	logger *logrus.Entry,
) (billing.Transaction, error) {
	octoDetails, ok := entity.Details().(details.OctoDetails)
	if !ok {
		logger.Error("Details is not of type OctoDetails")
		return nil, errors.New(errMsgInvalidDetailsType)
	}

	// Update details with notification data; a payment recovered from a lost prepare learns its uuid here.
	if octoDetails.OctoPaymentUUID() == "" {
		octoDetails = octoDetails.SetOctoPaymentUUID(notification.OctoPaymentUUID)
	}
	octoDetails = c.updateOctoDetailsFromNotification(octoDetails, notification)

	// Map Octo status to billing status
	oldStatus := entity.Status()
	entity = c.mapNotificationStatusToEntity(entity, notification.Status)

	entity = entity.SetDetails(octoDetails)
	updatedEntity, err := c.billingService.Save(ctx, entity)
	if err != nil {
		logger.WithError(err).WithField("octo_payment_uuid", notification.OctoPaymentUUID).
			Error("Failed to update transaction")
		return nil, err
	}

	logger.WithFields(logrus.Fields{
		"octo_payment_uuid":   notification.OctoPaymentUUID,
		"old_status":          oldStatus,
		"new_status":          updatedEntity.Status(),
		"notification_status": notification.Status,
	}).Info("Transaction status updated from Octo notification")

	return updatedEntity, nil
}

// updateOctoDetailsFromNotification updates OctoDetails with notification data
func (c *OctoController) updateOctoDetailsFromNotification(
	octoDetails details.OctoDetails,
	notification *octoapi.NotificationRequest,
) details.OctoDetails {
	return octoDetails.
		SetStatus(notification.Status).
		SetSignature(notification.Signature).
		SetHashKey(notification.HashKey).
		SetTransferSum(notification.GetTransferSum()).
		SetRefundedSum(notification.GetRefundedSum()).
		SetCardCountry(notification.GetCardCountry()).
		SetCardMaskedPan(notification.GetMaskedPan()).
		SetRrn(notification.GetRrn()).
		SetRiskLevel(notification.GetRiskLevel()).
		SetPayedTime(notification.GetPayedTime()).
		SetCardType(notification.GetCardType()).
		SetCardIsPhysical(notification.GetIsPhysicalCard())
}

// mapNotificationStatusToEntity maps Octo notification status to billing status
func (c *OctoController) mapNotificationStatusToEntity(
	entity billing.Transaction,
	octoStatus string,
) billing.Transaction {
	switch octoStatus {
	case octoapi.WaitingForCaptureStatus:
		return entity.SetStatus(billing.Pending)
	case octoapi.CancelledStatus:
		return entity.SetStatus(billing.Canceled)
	case octoapi.SucceededStatus:
		return entity.SetStatus(billing.Completed)
	default:
		return entity
	}
}

// handleCallback invokes the registered callback for pending transactions
func (c *OctoController) handleCallback(
	ctx context.Context,
	entity billing.Transaction,
	notification *octoapi.NotificationRequest,
	logger *logrus.Entry,
) (billing.Transaction, error) {
	// For WaitingForCapture status - blocking callback
	if notification.Status == octoapi.WaitingForCaptureStatus {
		if err := c.billingService.InvokeCallback(ctx, entity); err != nil {
			logger.WithError(err).WithField("octo_payment_uuid", notification.OctoPaymentUUID).
				Error("Callback error in Octo Handle")

			// Mark transaction as failed on callback error
			entity = entity.SetStatus(billing.Failed)
			updatedEntity, saveErr := c.billingService.Save(ctx, entity)
			if saveErr != nil {
				logger.WithError(saveErr).Error("Failed to save transaction after callback failure")
				return nil, saveErr
			}
			return updatedEntity, nil
		}
		return entity, nil
	}

	// For Succeeded and Cancelled statuses - non-blocking callback
	if notification.Status == octoapi.SucceededStatus || notification.Status == octoapi.CancelledStatus {
		if err := c.billingService.InvokeCallback(ctx, entity); err != nil {
			logger.WithError(err).WithField("octo_payment_uuid", notification.OctoPaymentUUID).
				Warn("Callback error on status change")
		}
	}

	return entity, nil
}

// sendCallbackResponse sends the final callback response to Octo
func (c *OctoController) sendCallbackResponse(
	w http.ResponseWriter,
	entity billing.Transaction,
	logger *logrus.Entry,
) error {
	octoDetails, ok := entity.Details().(details.OctoDetails)
	if !ok {
		logger.Error("Details is not of type OctoDetails in final response")
		http.Error(w, errMsgInvalidDetailsType, http.StatusInternalServerError)
		return errors.New(errMsgInvalidDetailsType)
	}

	// Determine final accept status for response
	acceptStatus := c.determineFinalAcceptStatus(octoDetails, entity.Status())

	callbackResponse := octoapi.CallbackResponse{
		AcceptStatus: &acceptStatus,
		FinalAmount:  octoapi.PtrFloat64(entity.Amount().Quantity()),
	}

	logger.WithFields(logrus.Fields{
		"octo_payment_uuid": octoDetails.OctoPaymentUUID(),
		"accept_status":     acceptStatus,
		"final_status":      entity.Status(),
	}).Info("Octo notification processed successfully")

	w.Header().Set("Content-Type", "application/json")
	return json.NewEncoder(w).Encode(callbackResponse)
}

// determineFinalAcceptStatus determines the final accept status for the callback response
func (c *OctoController) determineFinalAcceptStatus(
	_ details.OctoDetails,
	status billing.Status,
) string {
	// For failed or canceled transactions, return cancel status
	if status == billing.Failed || status == billing.Canceled {
		return octoapi.CancelStatus
	}

	// Default to capture status
	return octoapi.CaptureStatus
}

// checkAndUpdateStatusAsync checks the payment status via Octo API and updates the transaction.
// This runs in a background goroutine after responding with capture.
// It waits 3 seconds before checking to give Octo time to process the payment.
func (c *OctoController) checkAndUpdateStatusAsync(
	pool *pgxpool.Pool,
	tenantID uuid.UUID,
	entity billing.Transaction,
	notification octoapi.NotificationRequest,
	logger *logrus.Entry,
) {
	// Build background context with essential values from the original request
	ctx := context.Background()
	if pool != nil {
		ctx = composables.WithPool(ctx, pool)
	}
	if tenantID != uuid.Nil {
		ctx = composables.WithTenantID(ctx, tenantID)
	}
	ctx = context.WithValue(ctx, constants.LoggerKey, logger)

	logger.WithField("shop_transaction_id", notification.ShopTransactionId).
		Info("Scheduling payment status check after capture response")

	// Wait for Octo to process the capture before checking status
	time.Sleep(3 * time.Second)

	logger.WithField("shop_transaction_id", notification.ShopTransactionId).
		Info("Checking payment status after delay")

	// The status is asked of the shop the payment is bound to.
	creds, err := c.billingService.Credentials().ForTransaction(ctx, entity)
	if err != nil {
		logger.WithError(err).WithField("shop_transaction_id", notification.ShopTransactionId).
			Warn("Octo credentials of the transaction cannot be resolved")
		return
	}

	// Create API client
	apiClient := c.newAPIClient()

	// Create check status request
	req := octoapi.NewCheckStatusRequest(
		creds.Octo.ShopID,
		creds.Octo.Secret,
		notification.ShopTransactionId,
	)

	// Call check status API
	resp, httpResp, err := apiClient.StatusAPI.
		CheckStatus(ctx).
		CheckStatusRequest(*req).
		Execute()

	if httpResp != nil {
		if hErr := httpResp.Body.Close(); hErr != nil {
			logger.WithError(hErr).Warn("Failed to close check status response body")
		}
	}

	if err != nil {
		logger.WithError(err).WithField("shop_transaction_id", notification.ShopTransactionId).
			Warn("Failed to check payment status")
		return
	}

	if resp.GetError() != 0 {
		logger.WithFields(logrus.Fields{
			"shop_transaction_id": notification.ShopTransactionId,
			"error":               resp.GetError(),
			"err_message":         resp.GetErrMessage(),
		}).Warn("Octo check status returned error")
		return
	}

	newStatus := resp.Data.GetStatus()
	logger.WithFields(logrus.Fields{
		"shop_transaction_id": notification.ShopTransactionId,
		"octo_status":         newStatus,
		"current_status":      entity.Status(),
	}).Info("Received status from Octo check status API")

	// Update transaction if status changed to succeeded
	if newStatus == octoapi.SucceededStatus {
		entity = entity.SetStatus(billing.Completed)

		// Update details with new status
		if octoDetails, ok := entity.Details().(details.OctoDetails); ok {
			octoDetails = octoDetails.SetStatus(newStatus)
			entity = entity.SetDetails(octoDetails)
		}

		// Save updated transaction
		updatedEntity, saveErr := c.billingService.Save(ctx, entity)
		if saveErr != nil {
			logger.WithError(saveErr).Error("Failed to save transaction after check status")
			return
		}

		// Invoke callback for completed status (non-blocking)
		if err := c.billingService.InvokeCallback(ctx, updatedEntity); err != nil {
			logger.WithError(err).WithField("shop_transaction_id", notification.ShopTransactionId).
				Warn("Callback error after check status update")
		}

		logger.WithField("shop_transaction_id", notification.ShopTransactionId).
			Info("Transaction status updated to Completed after check status")
	}
}

// newAPIClient creates a new Octo API client
func (c *OctoController) newAPIClient() *octoapi.APIClient {
	configuration := octoapi.NewConfiguration()
	configuration.HTTPClient = &http.Client{
		Transport: c.logTransport,
	}
	return octoapi.NewAPIClient(configuration)
}
