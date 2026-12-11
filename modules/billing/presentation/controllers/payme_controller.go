// Package controllers provides this package.
package controllers

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/application"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
	"github.com/iota-uz/iota-sdk/pkg/di"
	paymeapi "github.com/iota-uz/payme"
	paymeauth "github.com/iota-uz/payme/auth"
	"github.com/sirupsen/logrus"
)

type PaymeController struct {
	billingService *services.BillingService
	payme          paymentsconfig.PaymeConfig
	basePath       string
	// statementAuth bounds full statement authentications (statementAuthBudget); known remembers keys that
	// authenticated, which are re-checked against their own connections outside that budget.
	statementAuthOnce sync.Once
	statementAuth     *tokenBucket
	known             *knownKeys
}

func NewPaymeController(billingService *services.BillingService, payme paymentsconfig.PaymeConfig, basePath string) application.Controller {
	return &PaymeController{
		billingService: billingService,
		payme:          payme,
		basePath:       basePath,
	}
}

func (c *PaymeController) Register(r *mux.Router) {
	router := r.PathPrefix(c.basePath).Subrouter()
	router.HandleFunc("", di.H(c.Handle))
}

func (c *PaymeController) Descriptor() application.ControllerDescriptor {
	return application.Descriptor("billing.payme", 0, application.Route("", c.basePath))
}

func (c *PaymeController) Handle(
	r *http.Request,
	w http.ResponseWriter,
	logger *logrus.Entry,
) {
	var (
		req             paymeapi.JSONRPCRequest
		successResponse *paymeapi.JSONRPCSuccessResponse
		errorResponse   *paymeapi.JSONRPCErrorResponse
	)

	logger.Info("Payme JSON-RPC request received")

	// Which key verifies the request depends on the merchant account of the transaction it names, so the
	// key itself is checked once that transaction is found (authenticate). A request that carries no
	// Payme credentials at all is refused here, before anything is looked up.
	if user, _, ok := r.BasicAuth(); !ok || user != c.payme.User {
		logger.Error("Payme authentication failed: no Payme credentials")
		errorResponse = &paymeapi.JSONRPCErrorResponse{
			Error: paymeapi.InsufficientPrivilegesError(),
		}
	}
	if errorResponse == nil && r.Method != http.MethodPost {
		logger.WithField("method", r.Method).Error("Invalid HTTP method for Payme")
		errorResponse = &paymeapi.JSONRPCErrorResponse{
			Error: paymeapi.MethodNotPOSTError(),
		}
	}

	if errorResponse == nil {
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			logger.WithError(err).Error("Failed to parse Payme JSON-RPC request")
			errorResponse = &paymeapi.JSONRPCErrorResponse{
				Error: paymeapi.JSONParseError(),
			}
		}
	}
	if errorResponse == nil {
		switch {
		case req.CancelTransactionRequestWrapper != nil:
			logger.Info("Processing Payme CancelTransaction request")
			cancelReq := req.CancelTransactionRequestWrapper
			resp, errRPC := c.cancel(r, &cancelReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    cancelReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: cancelReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						CancelTransactionResponse: resp,
					},
				}
			}
		case req.CheckPerformTransactionRequestWrapper != nil:
			logger.Info("Processing Payme CheckPerformTransaction request")
			checkPerformReq := req.CheckPerformTransactionRequestWrapper
			resp, errRPC := c.checkPerform(r, &checkPerformReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    checkPerformReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: checkPerformReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						CheckPerformTransactionResponse: resp,
					},
				}
			}
		case req.CheckTransactionRequestWrapper != nil:
			logger.Info("Processing Payme CheckTransaction request")
			checkReq := req.CheckTransactionRequestWrapper
			resp, errRPC := c.check(r, &checkReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    checkReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: checkReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						CheckTransactionResponse: resp,
					},
				}
			}
		case req.CreateTransactionRequestWrapper != nil:
			logger.Info("Processing Payme CreateTransaction request")
			createReq := req.CreateTransactionRequestWrapper
			resp, errRPC := c.create(r, &createReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    createReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: createReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						CreateTransactionResponse: resp,
					},
				}
			}
		case req.PerformTransactionRequestWrapper != nil:
			logger.Info("Processing Payme PerformTransaction request")
			performReq := req.PerformTransactionRequestWrapper
			resp, errRPC := c.perform(r, &performReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    performReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: performReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						PerformTransactionResponse: resp,
					},
				}
			}
		case req.GetStatementRequestWrapper != nil:
			logger.Info("Processing Payme GetStatement request")
			getStatementReq := req.GetStatementRequestWrapper
			resp, errRPC := c.getStatement(r, &getStatementReq.Params, logger)
			if errRPC != nil {
				errorResponse = &paymeapi.JSONRPCErrorResponse{
					Id:    getStatementReq.Id,
					Error: *errRPC,
				}
			} else {
				successResponse = &paymeapi.JSONRPCSuccessResponse{
					Id: getStatementReq.Id,
					Result: paymeapi.JSONRPCSuccessResponseResult{
						GetStatementResponse: resp,
					},
				}
			}

		default:
			logger.Error("Method not found in Payme request data")
			errorResponse = &paymeapi.JSONRPCErrorResponse{
				Error: paymeapi.MethodNotFoundInDataError(),
			}
		}
	}

	if errorResponse != nil {
		logger.WithField("error_code", errorResponse.Error.Code).Error("Payme request failed")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(errorResponse); err != nil {
			logger.WithError(err).Error("Failed to write Payme error response")
		}
		return
	}

	if successResponse != nil {
		logger.Info("Payme request completed successfully")
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(successResponse); err != nil {
			logger.WithError(err).Error("Failed to write Payme success response")
		}
		return
	}
}

func (c *PaymeController) check(httpReq *http.Request, r *paymeapi.CheckTransactionRequest, logger *logrus.Entry) (*paymeapi.CheckTransactionResponse, *paymeapi.JSONRPCErrorResponseError) {
	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		[]billing.DetailsFieldFilter{
			{
				Path:     []string{"id"},
				Operator: billing.OpEqual,
				Value:    r.Id,
			},
		},
	)
	if err != nil || len(entities) == 0 {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Transaction not found in CheckTransaction")
		errRPC := paymeapi.CheckTransactionTransactionNotFoundError()
		return nil, &errRPC
	}

	entity, errRPC := c.authenticate(httpReq, entities, paymeapi.CheckTransactionTransactionNotFoundError(), logger)
	if errRPC != nil {
		return nil, errRPC
	}

	paymeDetails, ok := entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails in CheckTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	resp := paymeapi.CheckTransactionResponse{
		CreateTime:  paymeDetails.CreatedTime(),
		PerformTime: paymeDetails.PerformTime(),
		CancelTime:  paymeDetails.CancelTime(),
		Transaction: paymeDetails.Transaction(),
		State:       paymeDetails.State(),
		Reason:      paymeapi.NullableInt32{},
	}

	if paymeDetails.Reason() != 0 {
		reason := paymeDetails.Reason()
		resp.Reason.Set(&reason)
	}

	logger.WithFields(logrus.Fields{
		"transaction_id": r.Id,
		"state":          paymeDetails.State(),
	}).Info("CheckTransaction completed")

	return &resp, nil
}

func (c *PaymeController) create(httpReq *http.Request, r *paymeapi.CreateTransactionRequest, logger *logrus.Entry) (*paymeapi.CreateTransactionResponse, *paymeapi.JSONRPCErrorResponseError) {
	filters := make([]billing.DetailsFieldFilter, 0, len(r.Account))
	for k, v := range r.Account {
		filters = append(filters, billing.DetailsFieldFilter{
			Path:     []string{"account", k},
			Operator: billing.OpEqual,
			Value:    v,
		})
	}
	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		filters,
	)
	active := activePaymeTransactions(entities)
	if err != nil || len(active) == 0 {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Invalid account in CreateTransaction")
		errRPC := paymeapi.InvalidAccountError()
		return nil, &errRPC
	}
	entity, errAuth := c.authenticate(httpReq, active, paymeapi.InvalidAccountError(), logger)
	if errAuth != nil {
		return nil, errAuth
	}

	amount := r.Amount / 100
	if math.Abs(entity.Amount().Quantity()-amount) >= 1e-9 {
		logger.WithFields(logrus.Fields{
			"expected_amount": entity.Amount().Quantity(),
			"provided_amount": amount,
			"transaction_id":  r.Id,
		}).Error("Invalid amount in CreateTransaction")
		errRPC := paymeapi.InvalidAmountError()
		return nil, &errRPC
	}

	paymeDetails, ok := entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails in CreateTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	if paymeDetails.ID() != "" && paymeDetails.ID() != r.Id {
		logger.WithFields(logrus.Fields{
			"existing_id":  paymeDetails.ID(),
			"requested_id": r.Id,
		}).Error("Transaction ID mismatch in CreateTransaction")
		errRPC := paymeapi.InvalidAccountError()
		return nil, &errRPC
	}

	paymeDetails = paymeDetails.
		SetID(r.Id).
		SetTime(r.Time).
		SetAccount(r.Account)

	if paymeDetails.CreatedTime() == 0 {
		paymeDetails = paymeDetails.SetCreatedTime(time.Now().UnixMilli())
	}

	entity = entity.
		SetDetails(paymeDetails)

	entity, err = c.billingService.Save(httpReq.Context(), entity)
	if err != nil {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Failed to save transaction in CreateTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	paymeDetails, ok = entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails after save in CreateTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	resp := &paymeapi.CreateTransactionResponse{
		CreateTime:  paymeDetails.CreatedTime(),
		Transaction: paymeDetails.Transaction(),
		State:       paymeDetails.State(),
	}

	if len(paymeDetails.Receivers()) > 0 {
		receivers := make([]paymeapi.Receiver, 0, len(paymeDetails.Receivers()))
		for _, r := range paymeDetails.Receivers() {
			receivers = append(receivers, paymeapi.Receiver{
				Id:     r.ID(),
				Amount: r.Amount(),
			})
		}
		resp.Receivers = receivers
	}

	logger.WithFields(logrus.Fields{
		"transaction_id": r.Id,
		"state":          paymeDetails.State(),
	}).Info("CreateTransaction completed successfully")

	return resp, nil
}

func (c *PaymeController) cancel(httpReq *http.Request, r *paymeapi.CancelTransactionRequest, logger *logrus.Entry) (*paymeapi.CancelTransactionResponse, *paymeapi.JSONRPCErrorResponseError) {
	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		[]billing.DetailsFieldFilter{
			{
				Path:     []string{"id"},
				Operator: billing.OpEqual,
				Value:    r.Id,
			},
		},
	)
	if err != nil || len(entities) == 0 {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Transaction not found in CancelTransaction")
		errRPC := paymeapi.CancelTransactionTransactionNotFoundError()
		return nil, &errRPC
	}

	entity, errRPC := c.authenticate(httpReq, entities, paymeapi.CancelTransactionTransactionNotFoundError(), logger)
	if errRPC != nil {
		return nil, errRPC
	}

	paymeDetails, ok := entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails in CancelTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	if paymeDetails.CancelTime() == 0 {
		paymeDetails = paymeDetails.SetCancelTime(time.Now().UnixMilli())
	}

	paymeDetails = paymeDetails.SetReason(r.Reason)

	oldState := paymeDetails.State()
	oldStatus := entity.Status()

	switch paymeDetails.State() {
	case paymeapi.TransactionStateCreated:
		paymeDetails = paymeDetails.SetState(paymeapi.TransactionStateCancelledBeforeCompletion)
		entity = entity.SetStatus(billing.Canceled)
	case paymeapi.TransactionStateCompleted:
		paymeDetails = paymeDetails.SetState(paymeapi.TransactionStateCancelledAfterCompletion)
		entity = entity.SetStatus(billing.Refunded)
	}

	entity = entity.SetDetails(paymeDetails)

	entity, err = c.billingService.Save(httpReq.Context(), entity)
	if err != nil {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Failed to save transaction in CancelTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	// Invoke callback for notification (non-blocking)
	if err := c.billingService.InvokeCallback(httpReq.Context(), entity); err != nil {
		logger.WithError(err).WithField("transaction_id", r.Id).Warn("Callback error on status change")
	}

	paymeDetails, ok = entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails after save in CancelTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	logger.WithFields(logrus.Fields{
		"transaction_id": r.Id,
		"old_state":      oldState,
		"new_state":      paymeDetails.State(),
		"old_status":     oldStatus,
		"new_status":     entity.Status(),
		"reason":         r.Reason,
	}).Info("CancelTransaction completed successfully")

	return &paymeapi.CancelTransactionResponse{
		Transaction: paymeDetails.Transaction(),
		CancelTime:  paymeDetails.CancelTime(),
		State:       paymeDetails.State(),
	}, nil
}

func (c *PaymeController) checkPerform(httpReq *http.Request, r *paymeapi.CheckPerformTransactionRequest, logger *logrus.Entry) (*paymeapi.CheckPerformTransactionResponse, *paymeapi.JSONRPCErrorResponseError) {
	filters := make([]billing.DetailsFieldFilter, 0, len(r.Account))
	for k, v := range r.Account {
		filters = append(filters, billing.DetailsFieldFilter{
			Path:     []string{"account", k},
			Operator: billing.OpEqual,
			Value:    v,
		})
	}
	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		filters,
	)
	active := activePaymeTransactions(entities)
	if err != nil || len(active) == 0 {
		logger.WithError(err).Error("Invalid account in CheckPerformTransaction")
		errRPC := paymeapi.CheckPerformTransactionInvalidAccountError()
		return nil, &errRPC
	}
	entity, errAuth := c.authenticate(httpReq, active, paymeapi.CheckPerformTransactionInvalidAccountError(), logger)
	if errAuth != nil {
		return nil, errAuth
	}

	amount := r.Amount / 100
	if math.Abs(entity.Amount().Quantity()-amount) >= 1e-9 {
		logger.WithFields(logrus.Fields{
			"expected_amount": entity.Amount().Quantity(),
			"provided_amount": amount,
		}).Error("Invalid amount in CheckPerformTransaction")
		errRPC := paymeapi.CheckPerformTransactionInvalidAmountError()
		return nil, &errRPC
	}

	paymeDetails, ok := entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails in CheckPerformTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	if paymeDetails.State() != paymeapi.TransactionStateCreated {
		logger.WithField("state", paymeDetails.State()).Error("Invalid transaction state in CheckPerformTransaction")
		errRPC := paymeapi.InvalidAccountError()
		return nil, &errRPC
	}

	if entity.Status() == billing.Created {
		entity = entity.SetStatus(billing.Pending)
	}

	entity = entity.
		SetDetails(
			paymeDetails.
				SetAccount(r.Account),
		)

	_, err = c.billingService.Save(httpReq.Context(), entity)
	if err != nil {
		logger.WithError(err).Error("Failed to save transaction in CheckPerformTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	logger.Info("CheckPerformTransaction completed successfully")

	return &paymeapi.CheckPerformTransactionResponse{
		Allow: true,
	}, nil
}

// merchantOf is a company's merchant account on one of its connections ("" for payments recorded without a
// binding, which are served by the company's current connection).
type merchantOf struct {
	tenantID     uuid.UUID
	connectionID string
	account      string
}

func accountOf(entity billing.Transaction) merchantOf {
	if binding := entity.Merchant(); !binding.IsZero() {
		return merchantOf{tenantID: entity.TenantID(), connectionID: binding.ConnectionID, account: binding.Account}
	}
	return merchantOf{tenantID: entity.TenantID(), account: billing.DetailsAccount(entity)}
}

// requesterConnections is the company connections whose Payme key r carries, found without reading the
// requested period:
//
//   - every company's current connection, when the credentials source lists them
//     (billing.ConnectionLister) — a connection is recognised before it has any payment;
//   - every connection and account Payme payments are recorded under (billing.MerchantDirectory, one row
//     per account), each verified with the credentials its newest payment resolves to — a cashbox the
//     company has left still reconciles its own payments.
//
// The work is proportional to the number of connections, not to the number of payments, and it runs at
// most statementAuthBudget times a minute whatever the request volume. A key that authenticated within
// knownKeyTTL is re-checked against its own connections instead, outside that budget, so invalid keys
// cannot starve the cashboxes that reconcile.
//
// None is InsufficientPrivileges, as is a deployment that offers neither listing: a statement is never
// answered without verifying the key. A credentials outage is a system error, never a partial answer.
func (c *PaymeController) requesterConnections(
	r *http.Request,
	logger *logrus.Entry,
) (map[merchantOf]bool, *paymeapi.JSONRPCErrorResponseError) {
	systemError := func(err error, msg string) (map[merchantOf]bool, *paymeapi.JSONRPCErrorResponseError) {
		logger.WithError(err).Error(msg)
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}
	c.statementAuthOnce.Do(func() {
		if c.statementAuth == nil {
			c.statementAuth = newTokenBucket(statementAuthBudget, time.Minute)
		}
		if c.known == nil {
			c.known = newKnownKeys()
		}
	})
	_, password, _ := r.BasicAuth()
	keyHash := sha256.Sum256([]byte(password))

	// A key that authenticated recently is re-checked against the connections it matched, with their
	// current credentials, outside the shared budget.
	if probes, ok := c.known.get(keyHash); ok {
		matched := map[merchantOf]bool{}
		for _, p := range probes {
			ok, err := c.verifies(r, p.transaction())
			if err != nil {
				return systemError(err, "Payme credentials of a merchant account cannot be resolved")
			}
			if ok {
				matched[p.merchant] = true
			}
		}
		if len(matched) > 0 {
			return matched, nil
		}
		c.known.forget(keyHash) // rotated out: the key goes back to the shared budget
	}

	if !c.statementAuth.allow() {
		return systemError(errors.New("statement authentication budget exhausted"), "GetStatement refused: too many statement requests")
	}
	matched := map[merchantOf]bool{}
	var probes []knownProbe
	sources := 0

	if lister, ok := c.billingService.Credentials().Source().(billing.ConnectionLister); ok {
		connections, err := lister.Connections(r.Context(), billing.Payme)
		switch {
		case errors.Is(err, billing.ErrConnectionsNotListed):
		case err != nil:
			return systemError(err, "Failed to list Payme connections in GetStatement")
		default:
			sources++
			for _, creds := range connections {
				if creds.Gateway != billing.Payme || creds.Payme == nil || creds.Validate() != nil {
					continue
				}
				if paymeauth.ValidateBasicAuth(r, c.payme.User, creds.Payme.SecretKey) == nil {
					p := knownProbe{
						merchant: merchantOf{tenantID: creds.TenantID, connectionID: creds.Binding.ConnectionID, account: creds.Binding.Account},
						binding:  creds.Binding,
					}
					matched[p.merchant] = true
					probes = append(probes, p)
				}
			}
		}
	}

	accounts, listed, err := c.billingService.MerchantAccounts(r.Context(), billing.Payme)
	if err != nil {
		return systemError(err, "Failed to list Payme merchant accounts in GetStatement")
	}
	if listed {
		sources++
		for _, account := range accounts {
			p := knownProbe{binding: account.Binding, account: account.Account, tenantID: account.TenantID}
			probe := p.transaction()
			ok, err := c.verifies(r, probe)
			if err != nil {
				return systemError(err, "Payme credentials of a merchant account cannot be resolved")
			}
			if ok {
				p.merchant = accountOf(probe)
				if !matched[p.merchant] {
					probes = append(probes, p)
				}
				matched[p.merchant] = true
			}
		}
	}

	if sources == 0 {
		logger.Error("GetStatement cannot authenticate: neither the credentials source nor the repository lists Payme connections")
	}
	if len(matched) == 0 {
		logger.Error("Payme authentication failed in GetStatement")
		errRPC := paymeapi.InsufficientPrivilegesError()
		return nil, &errRPC
	}
	c.known.put(keyHash, probes)
	return matched, nil
}

// knownProbe is a connection a statement key authenticated against, re-verified on its next use.
type knownProbe struct {
	merchant merchantOf
	tenantID uuid.UUID
	binding  billing.MerchantBinding
	account  string
}

// transaction is a payment of the probe's account, for CredentialsResolver.ForTransaction.
func (p knownProbe) transaction() billing.Transaction {
	tenantID, account := p.tenantID, p.account
	if tenantID == uuid.Nil {
		tenantID = p.merchant.tenantID
	}
	if account == "" {
		account = p.binding.Account
	}
	return billing.New(0, billing.UZS, billing.Payme,
		details.NewPaymeDetails("", details.PaymeWithMerchantID(account)),
		billing.WithTenantID(tenantID),
		billing.WithMerchant(p.binding),
	)
}

func activePaymeTransactions(entities []billing.Transaction) []billing.Transaction {
	active := make([]billing.Transaction, 0, len(entities))
	for _, entity := range entities {
		if entity.Status().IsActive() {
			active = append(active, entity)
		}
	}
	return active
}

// authenticate picks, among candidates the request may be about, the one transaction whose merchant
// account's key the request is signed with, and refuses the request when there is none.
//
// The key is never the environment's or the company's current one as such: it is the one the transaction's
// merchant binding resolves to (billing.CredentialsResolver.ForTransaction), so a payment opened under one
// Payme cashbox keeps being verified with that cashbox's key after the company rotates or moves to
// another cashbox. Candidates of several companies (an account value two companies both use) are told
// apart the same way; when more than one still matches, the request is ambiguous and refused.
func (c *PaymeController) authenticate(
	r *http.Request,
	candidates []billing.Transaction,
	ambiguous paymeapi.JSONRPCErrorResponseError,
	logger *logrus.Entry,
) (billing.Transaction, *paymeapi.JSONRPCErrorResponseError) {
	var (
		matched     []billing.Transaction
		unavailable bool
	)
	for _, candidate := range candidates {
		ok, err := c.verifies(r, candidate)
		if err != nil {
			unavailable = true
			logger.WithError(err).WithField("billing_transaction_id", candidate.ID()).Error("Payme credentials of the transaction cannot be resolved")
			continue
		}
		if ok {
			matched = append(matched, candidate)
		}
	}
	// An unresolved candidate might be the one the request is about: an outage is answered as a system
	// error (Payme retries) whatever the other candidates matched.
	switch {
	case unavailable:
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	case len(matched) > 1:
		logger.WithField("count", len(matched)).Error("Payme request matches several transactions")
		return nil, &ambiguous
	case len(matched) == 1:
		return matched[0], nil
	default:
		logger.Error("Payme authentication failed")
		errRPC := paymeapi.InsufficientPrivilegesError()
		return nil, &errRPC
	}
}

// verifies reports whether r carries the Payme key of entity's merchant account. A transaction whose
// account has no credentials any more (billing.ErrMerchantMismatch, ErrCredentialsNotConfigured) verifies
// nothing; an unreadable store is an error, never a fallback.
func (c *PaymeController) verifies(r *http.Request, entity billing.Transaction) (bool, error) {
	creds, err := c.billingService.Credentials().ForTransaction(r.Context(), entity)
	if errors.Is(err, billing.ErrCredentialsUnavailable) {
		return false, err
	}
	if err != nil {
		return false, nil //nolint:nilerr // a payment whose account has no credentials verifies no request
	}
	return paymeauth.ValidateBasicAuth(r, c.payme.User, creds.Payme.SecretKey) == nil, nil
}

func (c *PaymeController) perform(httpReq *http.Request, r *paymeapi.PerformTransactionRequest, logger *logrus.Entry) (*paymeapi.PerformTransactionResponse, *paymeapi.JSONRPCErrorResponseError) {
	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		[]billing.DetailsFieldFilter{
			{
				Path:     []string{"id"},
				Operator: billing.OpEqual,
				Value:    r.Id,
			},
		},
	)
	if err != nil || len(entities) == 0 {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Transaction not found in PerformTransaction")
		errRPC := paymeapi.PerformTransactionTransactionNotFoundError()
		return nil, &errRPC
	}

	entity, errRPC := c.authenticate(httpReq, entities, paymeapi.PerformTransactionTransactionNotFoundError(), logger)
	if errRPC != nil {
		return nil, errRPC
	}

	paymeDetails, ok := entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails in PerformTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	// A perform resolves by transaction id alone, so nothing on Payme's side
	// stops a customer paying a checkout the merchant has already stopped
	// honouring — refusing it is the merchant's job, and the protocol says so:
	// only states created and completed may be performed, everything else is
	// terminal and answers -31008. Completed stays allowed because a repeated
	// perform must be idempotent, not an error.
	//
	// Without this the transaction rides straight into InvokeCallback, whose
	// host may well answer nil for a status it does not consider relevant, and
	// a cancelled transaction is then stamped Completed: money accepted, with
	// no order left to apply it to. Answering Payme with an error instead
	// leaves the payment unconfirmed and Payme returns the funds.
	//
	// The refusal changes nothing on the transaction. It is already in the
	// state it was cancelled into, and rewriting it here would overwrite the
	// reason it carries.
	switch {
	case paymeDetails.State() != paymeapi.TransactionStateCreated &&
		paymeDetails.State() != paymeapi.TransactionStateCompleted,
		entity.Status() == billing.Canceled:
		logger.WithFields(logrus.Fields{
			"transaction_id": r.Id,
			"state":          paymeDetails.State(),
			"status":         entity.Status(),
		}).Error("Transaction is no longer payable in PerformTransaction")
		errRPC := paymeapi.PerformTransactionOperationNotAllowedError()
		return nil, &errRPC
	}

	// Invoke callback to validate transaction
	if err := c.billingService.InvokeCallback(httpReq.Context(), entity); err != nil {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Callback error in PerformTransaction")
		paymeDetails = paymeDetails.
			SetReason(paymeapi.CancelReasonExecutionError).
			SetState(paymeapi.TransactionStateCancelledBeforeCompletion).
			SetErrorCode(paymeapi.PerformTransactionErrorOperationNotAllowed)
		entity = entity.SetStatus(billing.Failed).SetDetails(paymeDetails)
		if _, saveErr := c.billingService.Save(httpReq.Context(), entity); saveErr != nil {
			logger.WithError(saveErr).Error("Failed to save callback error in PerformTransaction")
		}
		errRPC := paymeapi.PerformTransactionOperationNotAllowedError()
		return nil, &errRPC
	}

	oldState := paymeDetails.State()
	if paymeDetails.State() == paymeapi.TransactionStateCreated {
		paymeDetails = paymeDetails.
			SetState(paymeapi.TransactionStateCompleted).
			SetPerformTime(time.Now().UnixMilli())
	}

	entity = entity.
		SetStatus(billing.Completed).
		SetDetails(paymeDetails)

	entity, err = c.billingService.Save(httpReq.Context(), entity)
	if err != nil {
		logger.WithError(err).WithField("transaction_id", r.Id).Error("Failed to save transaction in PerformTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	paymeDetails, ok = entity.Details().(details.PaymeDetails)
	if !ok {
		logger.Error("Details is not of type PaymeDetails after save in PerformTransaction")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	logger.WithFields(logrus.Fields{
		"transaction_id": r.Id,
		"old_state":      oldState,
		"new_state":      paymeDetails.State(),
		"new_status":     billing.Completed,
	}).Info("PerformTransaction completed successfully")

	return &paymeapi.PerformTransactionResponse{
		Transaction: paymeDetails.Transaction(),
		State:       paymeDetails.State(),
		PerformTime: paymeDetails.PerformTime(),
	}, nil
}

func (c *PaymeController) getStatement(httpReq *http.Request, r *paymeapi.GetStatementRequest, logger *logrus.Entry) (*paymeapi.GetStatementResponse, *paymeapi.JSONRPCErrorResponseError) {
	// The requester is identified before the period is read: the company connections whose key the
	// request carries. A statement then lists only their payments, an empty one included.
	requester, errAuth := c.requesterConnections(httpReq, logger)
	if errAuth != nil {
		return nil, errAuth
	}

	entities, err := c.billingService.GetByDetailsFields(
		httpReq.Context(),
		billing.Payme,
		[]billing.DetailsFieldFilter{
			{
				Path:     []string{"time"},
				Operator: billing.OpBetween,
				Value:    [2]any{r.From, r.To},
			},
		},
	)
	if err != nil {
		logger.WithError(err).WithFields(logrus.Fields{
			"from": r.From,
			"to":   r.To,
		}).Error("Failed to get transactions in GetStatement")
		errRPC := paymeapi.InternalSystemError()
		return nil, &errRPC
	}

	own := make([]billing.Transaction, 0, len(entities))
	for _, entity := range entities {
		if requester[accountOf(entity)] {
			own = append(own, entity)
		}
	}
	entities = own

	sts := make([]paymeapi.StatementTransaction, 0, len(entities))
	for _, entity := range entities {
		paymeDetails, ok := entity.Details().(details.PaymeDetails)
		if !ok {
			logger.Error("Details is not of type PaymeDetails in GetStatement, skipping")
			continue
		}

		st := paymeapi.StatementTransaction{
			Id:          paymeDetails.ID(),
			Transaction: paymeDetails.Transaction(),
			Time:        paymeDetails.Time(),
			Amount:      entity.Amount().Quantity(),
			Account:     paymeDetails.Account(),
			CreateTime:  paymeDetails.CreatedTime(),
			PerformTime: paymeDetails.PerformTime(),
			CancelTime:  paymeDetails.CancelTime(),
			State:       paymeDetails.State(),
			Reason:      paymeapi.NullableInt32{},
		}

		if len(paymeDetails.Receivers()) > 0 {
			receivers := make([]paymeapi.Receiver, 0, len(paymeDetails.Receivers()))
			for _, r := range paymeDetails.Receivers() {
				receivers = append(receivers, paymeapi.Receiver{
					Id:     r.ID(),
					Amount: r.Amount(),
				})
			}
			st.Receivers = receivers
		}
		if paymeDetails.Reason() != 0 {
			reason := paymeDetails.Reason()
			st.Reason.Set(&reason)
		}

		sts = append(sts, st)
	}

	sort.Slice(sts, func(i, j int) bool {
		return sts[i].Time < sts[j].Time
	})

	logger.WithFields(logrus.Fields{
		"from":              r.From,
		"to":                r.To,
		"transaction_count": len(sts),
	}).Info("GetStatement completed successfully")

	return &paymeapi.GetStatementResponse{
		Transactions: sts,
	}, nil
}
