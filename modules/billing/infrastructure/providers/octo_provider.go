// Package providers provides this package.
package providers

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
	"github.com/iota-uz/iota-sdk/pkg/serrors"
	octoapi "github.com/iota-uz/octo"
)

// OctoConfig configures the Octo provider. The notify URL is the environment's; the shop and its secrets
// are the company's, read per payment through Credentials.
type OctoConfig struct {
	NotifyURL   string
	Credentials *billing.CredentialsResolver
}

// NewOctoProvider creates a new Octo provider with the given configuration.
func NewOctoProvider(
	config OctoConfig,
	logTransport *middleware.LogTransport,
) billing.Provider {
	return &octoProvider{
		config: config,
		logger: logTransport,
	}
}

type octoProvider struct {
	config OctoConfig
	logger *middleware.LogTransport
}

// Gateway returns the Octo gateway.
func (o *octoProvider) Gateway() billing.Gateway {
	return billing.Octo
}

// Create prepares a payment with Octo.
func (o *octoProvider) Create(ctx context.Context, t billing.Transaction) (billing.Transaction, error) {
	const op serrors.Op = "octoProvider.Create"
	octoDetails, err := toOctoDetails(t.Details())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	creds, t, err := credentialsForCreate(ctx, o.config.Credentials, t)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	shop := creds.Octo

	apiClient := newAPIClient(o.logger)

	initTime := t.CreatedAt().Format("2006-01-02 15:04:05")

	req := octoapi.PreparePaymentRequest{
		OctoShopId:        shop.ShopID,
		OctoSecret:        shop.Secret,
		ShopTransactionId: octoDetails.ShopTransactionID(),
		InitTime:          initTime,
		AutoCapture:       octoDetails.AutoCapture(),
		Test:              octoDetails.Test(),
		TotalSum:          t.Amount().Quantity(),
		Currency:          string(t.Amount().Currency()),
		Description:       octoDetails.Description(),
		ReturnUrl:         octoDetails.ReturnURL(),
		NotifyUrl:         o.config.NotifyURL,
	}

	resp, httpResp, err := apiClient.PaymentsAPI.
		PreparePaymentPost(ctx).
		PreparePaymentRequest(req).
		Execute()

	if httpResp != nil {
		if hErr := httpResp.Body.Close(); hErr != nil {
			log.Printf("failed to close http response body: %v", hErr)
		}
	}

	if err != nil {
		return nil, serrors.New(serrors.Internal, "").WithOp(op).WithCause(err)
	}

	if resp.ApiMessageForDevelopers != nil {
		log.Printf("Octo ApiMessageForDevelopers: %s", *resp.ApiMessageForDevelopers)
	}

	octoDetails = octoDetails.
		SetInitTime(initTime).
		SetOctoShopID(shop.ShopID).
		SetNotifyURL(o.config.NotifyURL)

	if resp.GetError() != 0 {
		octoDetails = octoDetails.
			SetError(resp.GetError()).
			SetErrMessage(resp.GetErrMessage())
	} else {
		octoDetails = octoDetails.
			SetOctoPaymentUUID(resp.Data.GetOctoPaymentUUID()).
			SetStatus(resp.Data.GetStatus()).
			SetOctoPayURL(resp.Data.GetOctoPayUrl()).
			SetRefundedSum(resp.Data.GetRefundedSum())
	}

	t = t.SetDetails(octoDetails)

	return t, nil
}

// ErrOctoCancelAfterCapture is returned when a merchant asks to cancel a
// payment Octo has already captured. Sending that money back is a refund — the
// TransactionManagement API's RefundPost — not a cancellation.
var ErrOctoCancelAfterCapture = errors.New("octo payment is captured; cancelling it would be a refund")

// Cancel abandons a payment the merchant no longer intends to take, and does so
// without calling Octo.
//
// Octo has no cancel endpoint: PreparePayment opens the payment, CheckStatus
// reads it, RefundPost sends captured money back, and SetAccept answers a hold.
// The status written here is what the merchant withdraws, and under manual
// capture (auto_capture=false, which is how a hold arises at all) it also
// releases the customer's money: Octo asks for the verdict on its notification,
// and OctoController.determineFinalAcceptStatus answers `cancel` for exactly
// the statuses below. So a customer who pays a link the merchant has abandoned
// has their authorisation released rather than captured — the hold is not
// stranded by writing this locally, it is resolved by it.
//
// A captured payment is refused rather than voided (ErrOctoCancelAfterCapture):
// its money exists, and recording it as never taken is how a refund gets
// skipped.
func (o *octoProvider) Cancel(_ context.Context, t billing.Transaction) (billing.Transaction, error) {
	octoDetails, err := toOctoDetails(t.Details())
	if err != nil {
		return nil, err
	}

	if octoDetails.Status() == octoapi.SucceededStatus || t.Status() == billing.Completed {
		return nil, ErrOctoCancelAfterCapture
	}

	return t.SetStatus(billing.Canceled), nil
}

// Refund processes a partial or full refund for Octo.
func (o *octoProvider) Refund(ctx context.Context, t billing.Transaction, amount float64) (billing.Transaction, error) {
	const op serrors.Op = "octoProvider.Refund"
	octoDetails, err := toOctoDetails(t.Details())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	if octoDetails.OctoPaymentUUID() == "" {
		return nil, serrors.New(serrors.Invalid, "cannot refund: octo_payment_uuid not found in details").WithOp(op)
	}

	// The refund goes to the shop that captured the payment, with that shop's secret.
	creds, err := credentialsForExisting(ctx, o.config.Credentials, t)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	apiClient := newAPIClient(o.logger)

	shopRefundID := fmt.Sprintf("ref_%s_%d", t.ID().String(), time.Now().UnixNano())

	req := octoapi.RefundRequest{
		OctoShopId:      creds.Octo.ShopID,
		OctoSecret:      creds.Octo.Secret,
		OctoPaymentUUID: octoDetails.OctoPaymentUUID(),
		ShopRefundId:    shopRefundID,
		Amount:          amount,
	}

	resp, httpResp, err := apiClient.TransactionManagementAPI.
		RefundPost(ctx).
		RefundRequest(req).
		Execute()

	if httpResp != nil {
		if hErr := httpResp.Body.Close(); hErr != nil {
			log.Printf("failed to close http response body: %v", hErr)
		}
	}

	if err != nil {
		return nil, serrors.New(serrors.Internal, "").WithOp(op).WithCause(err)
	}

	if resp.GetError() != 0 {
		return nil, serrors.New(serrors.Internal, fmt.Sprintf("octo refund error: %s", resp.GetErrMessage())).WithOp(op)
	}

	totalRefunded := octoDetails.RefundedSum() + amount
	if resp.Data != nil {
		octoDetails = octoDetails.SetRefundedSum(totalRefunded)
	}

	newStatus := billing.PartiallyRefunded
	if totalRefunded >= t.Amount().Quantity()-0.001 {
		newStatus = billing.Refunded
	}

	return t.SetDetails(octoDetails).SetStatus(newStatus), nil
}

// CheckStatus checks the current status of a transaction via Octo's API, asking the shop the payment was
// prepared in. This is used after responding with capture to get the final transaction status.
// Implements the billing.StatusChecker interface.
func (o *octoProvider) CheckStatus(ctx context.Context, t billing.Transaction) (*billing.StatusCheckResult, error) {
	const op serrors.Op = "octoProvider.CheckStatus"
	octoDetails, err := toOctoDetails(t.Details())
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}
	creds, err := credentialsForExisting(ctx, o.config.Credentials, t)
	if err != nil {
		return nil, serrors.Wrap(op, err)
	}

	apiClient := newAPIClient(o.logger)

	req := octoapi.NewCheckStatusRequest(creds.Octo.ShopID, creds.Octo.Secret, octoDetails.ShopTransactionID())

	resp, httpResp, err := apiClient.StatusAPI.
		CheckStatus(ctx).
		CheckStatusRequest(*req).
		Execute()

	if httpResp != nil {
		if hErr := httpResp.Body.Close(); hErr != nil {
			log.Printf("failed to close http response body: %v", hErr)
		}
	}

	if err != nil {
		return nil, serrors.New(serrors.Internal, "").WithOp(op).WithCause(err)
	}

	if resp.GetError() != 0 {
		return nil, serrors.New(serrors.Internal, fmt.Sprintf("octo check status error: %s", resp.GetErrMessage())).WithOp(op)
	}

	result := &billing.StatusCheckResult{
		Status:            resp.Data.GetStatus(),
		ShopTransactionID: resp.Data.GetShopTransactionId(),
		ProviderPaymentID: resp.Data.GetOctoPaymentUUID(),
	}

	return result, nil
}

func toOctoDetails(detailsObj details.Details) (details.OctoDetails, error) {
	octoDetails, ok := detailsObj.(details.OctoDetails)
	if !ok {
		return nil, serrors.NewInvalid(fmt.Sprintf("failed to cast details to OctoDetails: invalid type %T", detailsObj))
	}
	return octoDetails, nil
}

func newAPIClient(logTransport *middleware.LogTransport) *octoapi.APIClient {
	configuration := octoapi.NewConfiguration()
	configuration.HTTPClient = &http.Client{
		Transport: logTransport,
	}

	apiClient := octoapi.NewAPIClient(configuration)

	return apiClient
}
