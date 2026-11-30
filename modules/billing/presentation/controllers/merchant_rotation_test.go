package controllers

import (
	"context"
	"crypto/md5" //nolint:gosec // Click signs its callbacks with MD5; the tests sign the same way
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	paymeapi "github.com/iota-uz/payme"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/providers"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/config/stdconfig/paymentsconfig"
	"github.com/iota-uz/iota-sdk/pkg/middleware"
)

// These tests run two companies on test merchant accounts through a new payment, a retry and the gateway's
// callbacks, and change the companies' credentials between the operations: a key rotation on the same
// account, and a move to another account. Each operation must use the credentials of the account the
// payment was opened under — never the other company's, never the environment's, and never a newer account
// the payment does not belong to.

var (
	companyA = uuid.MustParse("00000000-0000-0000-0000-00000000000a")
	companyB = uuid.MustParse("00000000-0000-0000-0000-00000000000b")
	companyC = uuid.MustParse("00000000-0000-0000-0000-00000000000c")
)

func TestMerchantRotation_Payme_TwoCompanies(t *testing.T) {
	t.Parallel()

	src := credentials.NewMemorySource()
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a1")
	putPayme(t, src, companyB, "payme-b", "merchant-b", "key-b1")

	h := newRotationHarness(t, src)
	ctx, _ := newOutboxCtx()

	// New payments: each company's link carries its own merchant, and the payment is bound to it. Both use
	// the same account value, so the callbacks can only tell them apart by the key.
	a1 := h.createPayme(ctx, t, companyA, "order-1")
	b1 := h.createPayme(ctx, t, companyB, "order-1")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "payme-a", Version: 1, Account: "merchant-a"}, a1.Merchant())
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "payme-b", Version: 1, Account: "merchant-b"}, b1.Merchant())
	assert.Equal(t, "merchant-a", paymeLinkMerchant(t, a1))
	assert.Equal(t, "merchant-b", paymeLinkMerchant(t, b1))

	// Callbacks: the key of company A finds company A's payment, B's finds B's; an unknown key nothing.
	res := h.payme(ctx, t, "key-a1", "CheckPerformTransaction", map[string]any{"amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.Nil(t, res.Error, "company A's key verifies company A's payment")
	assert.Equal(t, billing.Pending, h.repo.get(a1.ID()).Status())
	assert.Equal(t, billing.Created, h.repo.get(b1.ID()).Status(), "company B's payment is not touched by company A's callback")

	res = h.payme(ctx, t, "key-b1", "CreateTransaction", map[string]any{"id": "payme-b1", "time": 1, "amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.Nil(t, res.Error, "company B's key verifies company B's payment")
	assert.Equal(t, "payme-b1", paymeDetails(t, h.repo.get(b1.ID())).ID())

	res = h.payme(ctx, t, "key-unknown", "CheckPerformTransaction", map[string]any{"amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)

	// Company A rotates its key on the same cashbox (version 2). Payme signs with the cashbox's current key,
	// so the payment opened under version 1 is verified with version 2 now, and the old key is refused.
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a2")
	res = h.payme(ctx, t, "key-a1", "CreateTransaction", map[string]any{"id": "payme-a1", "time": 1, "amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.NotNil(t, res.Error, "the rotated-out key no longer verifies")
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)
	res = h.payme(ctx, t, "key-a2", "CreateTransaction", map[string]any{"id": "payme-a1", "time": 1, "amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.Nil(t, res.Error, "the payment of the rotated cashbox is verified with its new key")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "payme-a", Version: 1, Account: "merchant-a"}, h.repo.get(a1.ID()).Merchant(),
		"the binding is not rewritten by a callback")

	// Company B moves to another cashbox (version 2 names merchant-b2). A new payment opens there…
	putPayme(t, src, companyB, "payme-b", "merchant-b2", "key-b2")
	b2 := h.createPayme(ctx, t, companyB, "order-2")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "payme-b", Version: 2, Account: "merchant-b2"}, b2.Merchant())
	assert.Equal(t, "merchant-b2", paymeLinkMerchant(t, b2))

	// …while the payment opened under the old cashbox stays there: a retry builds its link for the old
	// merchant, and its callbacks are verified with the old cashbox's key, not the new one.
	retried, err := h.service.Provider(billing.Payme).Create(ctx, h.repo.get(b1.ID()))
	require.NoError(t, err)
	assert.Equal(t, "merchant-b", paymeLinkMerchant(t, retried), "a retry keeps the account the payment was opened under")
	assert.Equal(t, b1.Merchant(), retried.Merchant())

	res = h.payme(ctx, t, "key-b2", "PerformTransaction", map[string]any{"id": "payme-b1"})
	require.NotNil(t, res.Error, "the new cashbox's key does not verify a payment of the old one")
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)
	res = h.payme(ctx, t, "key-b1", "PerformTransaction", map[string]any{"id": "payme-b1"})
	require.Nil(t, res.Error, "the old cashbox's key still verifies its own payment")
	assert.Equal(t, billing.Completed, h.repo.get(b1.ID()).Status())

	// A statement lists only the payments of the cashbox whose key asks for it.
	res = h.payme(ctx, t, "key-b1", "GetStatement", map[string]any{"from": 0, "to": 10})
	require.Nil(t, res.Error)
	assert.Equal(t, []string{"payme-b1"}, statementIDs(t, res))
	res = h.payme(ctx, t, "key-a2", "GetStatement", map[string]any{"from": 0, "to": 10})
	require.Nil(t, res.Error)
	assert.Equal(t, []string{"payme-a1"}, statementIDs(t, res))

	// A statement is authenticated before the period is read: a period with no payment of the requester —
	// empty, or holding only another company's payments — is an empty statement for its key and a refusal
	// for an unknown key.
	res = h.payme(ctx, t, "key-b2", "CreateTransaction", map[string]any{"id": "payme-b2", "time": 50, "amount": 12500, "account": map[string]any{"order_id": "order-2"}})
	require.Nil(t, res.Error)
	for _, period := range []map[string]any{{"from": 1000, "to": 2000}, {"from": 50, "to": 50}} {
		res = h.payme(ctx, t, "key-a2", "GetStatement", period)
		require.Nil(t, res.Error, period)
		assert.Empty(t, statementIDs(t, res), period)
		res = h.payme(ctx, t, "key-unknown", "GetStatement", period)
		require.NotNil(t, res.Error, period)
		assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code, period)
	}

	// Once the old version is gone, the old payment has no credentials: it is refused, never served with
	// the company's new cashbox.
	src.Forget(companyB, billing.Payme, "payme-b", 1)
	for _, key := range []string{"key-b1", "key-b2"} {
		res = h.payme(ctx, t, key, "CheckTransaction", map[string]any{"id": "payme-b1"})
		require.NotNil(t, res.Error, key)
		assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code, key)
	}
}

func TestMerchantRotation_Click_TwoCompanies(t *testing.T) {
	t.Parallel()

	var (
		reversalsMu sync.Mutex
		reversals   []string
	)
	clickAPI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reversalsMu.Lock()
		reversals = append(reversals, r.URL.Path+" "+strings.SplitN(r.Header.Get("Auth"), ":", 2)[0])
		reversalsMu.Unlock()
		_, _ = w.Write([]byte(`{"error_code":0,"error_note":"Success"}`))
	}))
	t.Cleanup(clickAPI.Close)

	src := credentials.NewMemorySource()
	putClick(t, src, companyA, "click-a", 101, 501, "click-key-a1")
	putClick(t, src, companyB, "click-b", 201, 601, "click-key-b1")

	h := newRotationHarness(t, src, withClickAPI(clickAPI))
	ctx, _ := newOutboxCtx()

	// New payments of both companies under the same merchant_trans_id.
	a1 := h.createClick(ctx, t, companyA, "sale-1")
	b1 := h.createClick(ctx, t, companyB, "sale-1")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "click-a", Version: 1, Account: "101"}, a1.Merchant())
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "click-b", Version: 1, Account: "201"}, b1.Merchant())
	assert.Contains(t, clickDetails(t, a1).Link(), "service_id=101")
	assert.Contains(t, clickDetails(t, b1).Link(), "service_id=201")

	// Prepare: each company's service and key reach only that company's payment.
	require.Equal(t, http.StatusOK, h.clickPrepare(ctx, t, 101, "click-key-a1", 7001, "sale-1", 1000))
	assert.Equal(t, billing.Pending, h.repo.get(a1.ID()).Status())
	assert.Equal(t, billing.Created, h.repo.get(b1.ID()).Status())
	require.Equal(t, http.StatusBadRequest, h.clickPrepare(ctx, t, 201, "click-key-a1", 7002, "sale-1", 1000),
		"company A's key does not sign for company B's service")
	require.Equal(t, http.StatusOK, h.clickPrepare(ctx, t, 201, "click-key-b1", 7002, "sale-1", 1000))
	assert.Equal(t, billing.Pending, h.repo.get(b1.ID()).Status())

	// Company A rotates the key of the same service: Click signs with the new key from now on.
	putClick(t, src, companyA, "click-a", 101, 501, "click-key-a2")
	require.Equal(t, http.StatusBadRequest, h.clickComplete(ctx, t, h.repo.get(a1.ID()), 101, "click-key-a1"))
	require.Equal(t, http.StatusOK, h.clickComplete(ctx, t, h.repo.get(a1.ID()), 101, "click-key-a2"))
	assert.Equal(t, billing.Completed, h.repo.get(a1.ID()).Status())

	// Company B moves to another service. New payments open there; the payment already prepared under the
	// old service completes with the old service's key and is reversed through the old service.
	b4 := h.createClick(ctx, t, companyB, "sale-4") // unpaid when the company moves
	putClick(t, src, companyB, "click-b", 202, 602, "click-key-b2")

	// Creating the invoice again under the same merchant_trans_id after the move resumes the unpaid one
	// under the service it was bound to, instead of opening a second invoice on the new service.
	retried := h.createClick(ctx, t, companyB, "sale-4")
	assert.Equal(t, b4.ID(), retried.ID())
	assert.Equal(t, b4.Merchant(), retried.Merchant())
	assert.Contains(t, clickDetails(t, retried).Link(), "service_id=201")
	_, err := h.service.Create(ctx, &services.CreateTransactionCommand{
		TenantID: companyB, Quantity: 2000, Currency: billing.UZS, Gateway: billing.Click,
		Details: details.NewClickDetails("sale-4", details.ClickWithParams(map[string]any{})),
	})
	require.ErrorIs(t, err, billing.ErrOperationMismatch, "another amount under the same invoice id is refused")

	b2 := h.createClick(ctx, t, companyB, "sale-2")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "click-b", Version: 2, Account: "202"}, b2.Merchant())
	assert.Contains(t, clickDetails(t, b2).Link(), "service_id=202")

	require.Equal(t, http.StatusBadRequest, h.clickComplete(ctx, t, h.repo.get(b1.ID()), 202, "click-key-b2"),
		"the new service does not complete a payment of the old one")
	require.Equal(t, http.StatusOK, h.clickComplete(ctx, t, h.repo.get(b1.ID()), 201, "click-key-b1"))
	assert.Equal(t, billing.Completed, h.repo.get(b1.ID()).Status())

	_, err = h.service.Refund(ctx, &services.RefundTransactionCommand{TransactionID: b1.ID(), Quantity: 1000})
	require.NoError(t, err)
	_, err = h.service.Refund(ctx, &services.RefundTransactionCommand{TransactionID: a1.ID(), Quantity: 1000})
	require.NoError(t, err)
	reversalsMu.Lock()
	assert.Equal(t, []string{
		"/payment/reversal/201/7002 601", // company B's old service, with its merchant user
		"/payment/reversal/101/7001 501", // company A's service, rotated key
	}, reversals)
	reversalsMu.Unlock()
}

func TestMerchantRotation_Octo_TwoCompanies(t *testing.T) {
	t.Parallel()

	octo := newFakeOcto(t)
	src := credentials.NewMemorySource()
	putOcto(t, src, companyA, "octo-a", 11, "hash-a1")
	putOcto(t, src, companyB, "octo-b", 22, "hash-b1")

	h := newRotationHarness(t, src, withOctoAPI(octo.server))
	ctx, _ := newOutboxCtx()

	// New payments are prepared in each company's own shop, with that shop's secret.
	a1 := h.createOcto(ctx, t, companyA, "shop-tx-a1")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo-a", Version: 1, Account: "11"}, a1.Merchant())

	// Company B's prepare is accepted by Octo but its result is lost (the save fails). The payment stays
	// stored with its binding to shop 22.
	h.repo.failProvidedSave()
	_, err := h.service.Create(ctx, octoCommand(companyB, "shop-tx-b1"))
	require.Error(t, err)

	// Company B moves to shop 33 before retrying. The retry of the same operation resumes the stored payment
	// in shop 22 — where Octo already has it — and not in the new shop.
	putOcto(t, src, companyB, "octo-b", 33, "hash-b3")
	b1 := h.createOcto(ctx, t, companyB, "shop-tx-b1")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo-b", Version: 1, Account: "22"}, b1.Merchant())
	assert.Len(t, h.repo.all(), 2, "the retry resumed the stored payment instead of opening another")
	b2 := h.createOcto(ctx, t, companyB, "shop-tx-b2")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo-b", Version: 2, Account: "33"}, b2.Merchant())
	assert.Equal(t, []string{
		"11 shop-tx-a1 secret-hash-a1",
		"22 shop-tx-b1 secret-hash-b1",
		"22 shop-tx-b1 secret-hash-b1",
		"33 shop-tx-b2 secret-hash-b3",
	}, octo.prepared())

	// A retry of an operation whose result is saved returns the stored payment and calls Octo no more, even
	// after the company moved shops.
	settled, err := h.service.Create(ctx, octoCommand(companyB, "shop-tx-b1"))
	require.NoError(t, err)
	assert.Equal(t, b1.ID(), settled.ID())
	assert.Len(t, octo.prepared(), 4)
	settledOther := octoCommand(companyB, "shop-tx-b1")
	settledOther.Quantity = 600
	_, err = h.service.Create(ctx, settledOther)
	require.ErrorIs(t, err, billing.ErrOperationMismatch, "a settled operation is not returned for another amount")

	// A retry with another amount than the claimed payment is refused: Octo holds the first one.
	h.repo.failProvidedSave()
	_, err = h.service.Create(ctx, octoCommand(companyB, "shop-tx-b5"))
	require.Error(t, err)
	mismatched := octoCommand(companyB, "shop-tx-b5")
	mismatched.Quantity = 600
	_, err = h.service.Create(ctx, mismatched)
	require.ErrorIs(t, err, billing.ErrOperationMismatch)

	// Octo's notification arrives while the prepare call is still in flight: the payment is recorded from
	// it, and the call's own result, saved afterwards, does not overwrite it.
	octo.duringPrepare("shop-tx-b6", func() {
		assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-b6", "uuid-shop-tx-b6", "hash-b3"))
	})
	b6 := h.createOcto(ctx, t, companyB, "shop-tx-b6")
	assert.Equal(t, billing.Completed, b6.Status())
	assert.Equal(t, "succeeded", b6.Details().(details.OctoDetails).Status())

	// Another prepare of company B, now in shop 33, is accepted by Octo and its result lost; Octo's
	// notification arrives before any retry. The claimed payment is recovered from it — signed with the
	// hash of the shop it is bound to — and a hash of another shop does not recover it.
	h.repo.failProvidedSave()
	_, err = h.service.Create(ctx, octoCommand(companyB, "shop-tx-b9"))
	require.Error(t, err)
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-b9", "uuid-shop-tx-b9", "hash-b1"),
		"another shop's hash does not recover the payment")
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-b9", "uuid-shop-tx-b2", "hash-b3"),
		"a valid notification of another payment of the shop, re-addressed to this one, does not recover it")
	assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-b9", "uuid-shop-tx-b9", "hash-b3"))
	recovered, err := h.service.GetByDetailsFields(ctx, billing.Octo, []billing.DetailsFieldFilter{
		{Path: []string{"octo_payment_uuid"}, Operator: billing.OpEqual, Value: "uuid-shop-tx-b9"},
	})
	require.NoError(t, err)
	require.Len(t, recovered, 1)
	assert.Equal(t, billing.Completed, recovered[0].Status())
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo-b", Version: 2, Account: "33"}, recovered[0].Merchant())

	// While an attempt holds an operation, another attempt does not call Octo a second time.
	held, err := h.repo.ClaimOperation(ctx, billing.New(500, billing.UZS, billing.Octo,
		details.NewOctoDetails("shop-tx-a7"), billing.WithTenantID(companyA)), "shop-tx-a7", time.Minute,
		func(context.Context) (billing.MerchantBinding, error) {
			return billing.MerchantBinding{ConnectionID: "octo-a", Version: 1, Account: "11"}, nil
		})
	require.NoError(t, err)
	calls := len(octo.prepared())
	_, err = h.service.Create(ctx, octoCommand(companyA, "shop-tx-a7"))
	require.ErrorIs(t, err, billing.ErrOperationInProgress)
	assert.Len(t, octo.prepared(), calls)
	require.NoError(t, h.repo.ReleaseOperation(ctx, held.Transaction.ID(), held.Token))

	// A notification is verified with the hash of the shop its payment was prepared in.
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-a1", "uuid-shop-tx-a1", "hash-b1"),
		"company B's hash does not verify company A's payment")
	assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-a1", "uuid-shop-tx-a1", "hash-a1"))
	assert.Equal(t, billing.Completed, h.repo.get(a1.ID()).Status())

	// Company A rotates the hash of the same shop: the old hash is refused for its payment from now on.
	putOcto(t, src, companyA, "octo-a", 11, "hash-a2")
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-a1", "uuid-shop-tx-a1", "hash-a1"))
	assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-a1", "uuid-shop-tx-a1", "hash-a2"))

	// Company B's payment prepared in shop 22 is verified with shop 22's hash, not the new shop's; the
	// payment opened in shop 33 with shop 33's.
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-b1", "uuid-shop-tx-b1", "hash-b3"))
	assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-b1", "uuid-shop-tx-b1", "hash-b1"))
	assert.Equal(t, billing.Completed, h.repo.get(b1.ID()).Status())
	assert.Equal(t, http.StatusBadRequest, h.octoNotify(ctx, t, "shop-tx-b2", "uuid-shop-tx-b2", "hash-b1"))
	assert.Equal(t, http.StatusOK, h.octoNotify(ctx, t, "shop-tx-b2", "uuid-shop-tx-b2", "hash-b3"))
}

// A statement is authenticated by connection, before and independently of the period's payments.
func TestMerchantRotation_PaymeStatementByConnection(t *testing.T) {
	t.Parallel()

	src := credentials.NewMemorySource()
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a")
	putPayme(t, src, companyC, "payme-c", "merchant-c", "key-c")
	h := newRotationHarness(t, src)
	ctx, _ := newOutboxCtx()

	// Company C is connected and has no payment at all: its key gets an empty statement.
	res := h.payme(ctx, t, "key-c", "GetStatement", map[string]any{"from": 0, "to": 100})
	require.Nil(t, res.Error)
	assert.Empty(t, statementIDs(t, res))

	// Company A pays through connection payme-a, then opens connection payme-a-alt for the same Payme
	// merchant id with another key. Each key reaches only its own connection's payments.
	h.createPayme(ctx, t, companyA, "order-1")
	res = h.payme(ctx, t, "key-a", "CreateTransaction", map[string]any{"id": "pa-1", "time": 10, "amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.Nil(t, res.Error)
	putPayme(t, src, companyA, "payme-a-alt", "merchant-a", "key-alt")
	h.createPayme(ctx, t, companyA, "order-2")
	res = h.payme(ctx, t, "key-alt", "CreateTransaction", map[string]any{"id": "pa-2", "time": 20, "amount": 12500, "account": map[string]any{"order_id": "order-2"}})
	require.Nil(t, res.Error)

	res = h.payme(ctx, t, "key-a", "GetStatement", map[string]any{"from": 0, "to": 100})
	require.Nil(t, res.Error)
	assert.Equal(t, []string{"pa-1"}, statementIDs(t, res))
	res = h.payme(ctx, t, "key-alt", "GetStatement", map[string]any{"from": 0, "to": 100})
	require.Nil(t, res.Error)
	assert.Equal(t, []string{"pa-2"}, statementIDs(t, res))

	res = h.payme(ctx, t, "key-unknown", "GetStatement", map[string]any{"from": 0, "to": 100})
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)
}

// storeless hides the OperationStore of a repository.
type storeless struct{ billing.Repository }

// An Octo prepare is a remote operation: without a durable claim it is refused before Octo is called.
func TestMerchantRotation_OctoNeedsADurableClaim(t *testing.T) {
	t.Parallel()
	octo := newFakeOcto(t)
	src := credentials.NewMemorySource()
	putOcto(t, src, companyA, "octo-a", 11, "hash-a1")
	h := newRotationHarness(t, src, withOctoAPI(octo.server))
	ctx, _ := newOutboxCtx()

	for name, svc := range map[string]*services.BillingService{
		"repository without OperationStore": services.NewBillingService(storeless{h.repo}, []billing.Provider{h.service.Provider(billing.Octo)},
			noopEventBus{}, services.WithCredentials(billing.NewCredentialsResolver(src))),
		"no credentials resolver": services.NewBillingService(h.repo, []billing.Provider{h.service.Provider(billing.Octo)}, noopEventBus{}),
	} {
		_, err := svc.Create(ctx, octoCommand(companyA, "shop-tx-"+name))
		require.ErrorIs(t, err, billing.ErrOperationStoreRequired, name)
	}
	assert.Empty(t, octo.prepared())
}

// A service built without credentials refuses a statement instead of failing.
func TestMerchantRotation_StatementWithoutCredentialsIsRefused(t *testing.T) {
	t.Parallel()
	ctx, _ := newOutboxCtx()
	ctrl := &PaymeController{
		billingService: services.NewBillingService(newMemoryRepo(), nil, noopEventBus{}),
		payme:          paymentsconfig.PaymeConfig{User: "Paycom"},
	}
	h := &rotationHarness{}
	res := h.paymeWith(ctx, t, ctrl, "any", "GetStatement", map[string]any{"from": 0, "to": 1})
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InsufficientPrivilegesError().Code, res.Error.Code)
}

// A company without a connection opens no payment: nothing is taken from the environment or from another
// company, even when another company is configured and the process has PAYMENTS_* credentials.
func TestMerchantRotation_UnconfiguredCompanyOpensNoPayment(t *testing.T) {
	t.Parallel()

	src := credentials.NewMemorySource()
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a1")
	h := newRotationHarness(t, src)
	ctx, _ := newOutboxCtx()

	_, err := h.service.Create(ctx, &services.CreateTransactionCommand{
		TenantID: companyC,
		Quantity: 125,
		Currency: billing.UZS,
		Gateway:  billing.Payme,
		Details:  details.NewPaymeDetails("c-1", details.PaymeWithAccount(map[string]any{"order_id": "order-c"})),
	})
	require.ErrorIs(t, err, billing.ErrCredentialsNotConfigured)
	assert.Empty(t, h.repo.all())
}

// --- harness ---

type rotationHarness struct {
	repo    *memoryRepo
	service *services.BillingService
	payme   func(ctx context.Context, t *testing.T, key, method string, params map[string]any) paymeResult
	click   *ClickController
	octo    *OctoController
}

type harnessConfig struct {
	click    providers.ClickConfig
	octoBase http.RoundTripper
}

type harnessOption func(*harnessConfig)

func withClickAPI(server *httptest.Server) harnessOption {
	return func(c *harnessConfig) {
		c.click.APIURL = server.URL
		c.click.HTTPClient = server.Client()
	}
}

// withOctoAPI sends the Octo client's calls to server instead of Octo.
func withOctoAPI(server *httptest.Server) harnessOption {
	return func(c *harnessConfig) {
		target, _ := url.Parse(server.URL)
		c.octoBase = redirectTransport{target: target, base: server.Client().Transport}
	}
}

type redirectTransport struct {
	target *url.URL
	base   http.RoundTripper
}

func (r redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	out := req.Clone(req.Context())
	out.URL.Scheme, out.URL.Host, out.Host = r.target.Scheme, r.target.Host, ""
	return r.base.RoundTrip(out)
}

func newRotationHarness(t *testing.T, src billing.CredentialsSource, opts ...harnessOption) *rotationHarness {
	t.Helper()

	resolver := billing.NewCredentialsResolver(src)
	cfg := harnessConfig{click: providers.ClickConfig{URL: "https://my.click.uz", Credentials: resolver}}
	for _, opt := range opts {
		opt(&cfg)
	}
	clickCfg := cfg.click
	repo := newMemoryRepo()
	logTransport := middleware.NewLogTransport(logrus.New(), nil, false, false, "octo-test")
	if cfg.octoBase != nil {
		logTransport.Base = cfg.octoBase
	}
	service := services.NewBillingService(repo, []billing.Provider{
		providers.NewPaymeProvider(providers.PaymeConfig{URL: "https://checkout.test.paycom.uz", Credentials: resolver}),
		providers.NewClickProvider(clickCfg),
		providers.NewOctoProvider(providers.OctoConfig{Credentials: resolver}, logTransport),
	}, noopEventBus{}, services.WithCredentials(resolver))

	h := &rotationHarness{
		repo:    repo,
		service: service,
		click:   &ClickController{billingService: service},
		octo:    &OctoController{billingService: service, logTransport: logTransport},
	}
	paymeCtrl := h.paymeController()
	h.payme = func(ctx context.Context, t *testing.T, key, method string, params map[string]any) paymeResult {
		t.Helper()
		return h.paymeWith(ctx, t, paymeCtrl, key, method, params)
	}
	return h
}

func (h *rotationHarness) paymeController() *PaymeController {
	return &PaymeController{billingService: h.service, payme: paymentsconfig.PaymeConfig{User: "Paycom"}}
}

func (h *rotationHarness) paymeWith(ctx context.Context, t *testing.T, ctrl *PaymeController, key, method string, params map[string]any) paymeResult {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/billing/payme", strings.NewReader(string(body)))
	r.SetBasicAuth("Paycom", key)
	w := httptest.NewRecorder()
	ctrl.Handle(r, w, logrus.NewEntry(logrus.New()))
	var res paymeResult
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &res), w.Body.String())
	return res
}

type paymeResult struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code int32 `json:"code"`
	} `json:"error"`
}

func statementIDs(t *testing.T, res paymeResult) []string {
	t.Helper()
	var statement struct {
		Transactions []struct {
			ID string `json:"id"`
		} `json:"transactions"`
	}
	require.NoError(t, json.Unmarshal(res.Result, &statement))
	ids := make([]string, 0, len(statement.Transactions))
	for _, tx := range statement.Transactions {
		ids = append(ids, tx.ID)
	}
	return ids
}

func (h *rotationHarness) createPayme(ctx context.Context, t *testing.T, tenantID uuid.UUID, order string) billing.Transaction {
	t.Helper()
	tx, err := h.service.Create(ctx, &services.CreateTransactionCommand{
		TenantID: tenantID,
		Quantity: 125,
		Currency: billing.UZS,
		Gateway:  billing.Payme,
		Details:  details.NewPaymeDetails(uuid.NewString(), details.PaymeWithAccount(map[string]any{"order_id": order})),
	})
	require.NoError(t, err)
	return tx
}

func (h *rotationHarness) createClick(ctx context.Context, t *testing.T, tenantID uuid.UUID, merchantTransID string) billing.Transaction {
	t.Helper()
	tx, err := h.service.Create(ctx, &services.CreateTransactionCommand{
		TenantID: tenantID,
		Quantity: 1000,
		Currency: billing.UZS,
		Gateway:  billing.Click,
		Details:  details.NewClickDetails(merchantTransID, details.ClickWithParams(map[string]any{})),
	})
	require.NoError(t, err)
	return tx
}

const clickSignTime = "2026-11-30 10:00:00"

func (h *rotationHarness) clickPrepare(ctx context.Context, t *testing.T, serviceID int64, key string, clickTransID int64, merchantTransID string, amount float64) int {
	t.Helper()
	amountStr := fmt.Sprintf("%.2f", amount)
	sign := md5Hex(fmt.Sprintf("%d%d%s%s%s%d%s", clickTransID, serviceID, key, merchantTransID, amountStr, 0, clickSignTime))
	form := url.Values{
		"click_trans_id":    {strconv.FormatInt(clickTransID, 10)},
		"service_id":        {strconv.FormatInt(serviceID, 10)},
		"click_paydoc_id":   {"1"},
		"merchant_trans_id": {merchantTransID},
		"amount":            {amountStr},
		"action":            {"0"},
		"error":             {"0"},
		"error_note":        {"Success"},
		"sign_time":         {clickSignTime},
		"sign_string":       {sign},
	}
	return h.clickPost(ctx, form, h.click.Prepare)
}

func (h *rotationHarness) clickComplete(ctx context.Context, t *testing.T, tx billing.Transaction, serviceID int64, key string) int {
	t.Helper()
	d := clickDetails(t, tx)
	amountStr := fmt.Sprintf("%.2f", tx.Amount().Quantity())
	sign := md5Hex(fmt.Sprintf("%d%d%s%s%d%s%d%s", d.PaymentID(), serviceID, key, d.MerchantTransID(), d.MerchantPrepareID(), amountStr, 1, clickSignTime))
	form := url.Values{
		"click_trans_id":      {strconv.FormatInt(d.PaymentID(), 10)},
		"service_id":          {strconv.FormatInt(serviceID, 10)},
		"click_paydoc_id":     {"1"},
		"merchant_trans_id":   {d.MerchantTransID()},
		"merchant_prepare_id": {strconv.FormatInt(d.MerchantPrepareID(), 10)},
		"amount":              {amountStr},
		"action":              {"1"},
		"error":               {"0"},
		"error_note":          {"Success"},
		"sign_time":           {clickSignTime},
		"sign_string":         {sign},
	}
	return h.clickPost(ctx, form, h.click.Complete)
}

func (h *rotationHarness) clickPost(ctx context.Context, form url.Values, handler func(*http.Request, http.ResponseWriter, *logrus.Entry)) int {
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/billing/click", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	handler(r, w, logrus.NewEntry(logrus.New()))
	return w.Code
}

func (h *rotationHarness) octoNotify(ctx context.Context, t *testing.T, shopTransactionID, paymentUUID, hash string) int {
	t.Helper()
	const status = "succeeded"
	digest := sha1.Sum([]byte(hash + paymentUUID + status)) //nolint:gosec // Octo signs its notifications with SHA-1
	body, err := json.Marshal(map[string]any{
		"shop_transaction_id": shopTransactionID,
		"octo_payment_UUID":   paymentUUID,
		"status":              status,
		"signature":           hex.EncodeToString(digest[:]),
		"hash_key":            "hk",
	})
	require.NoError(t, err)
	r := httptest.NewRequestWithContext(ctx, http.MethodPost, "/billing/octo", strings.NewReader(string(body)))
	w := httptest.NewRecorder()
	h.octo.Handle(r, w, logrus.NewEntry(logrus.New()))
	return w.Code
}

func octoCommand(tenantID uuid.UUID, shopTransactionID string) *services.CreateTransactionCommand {
	return &services.CreateTransactionCommand{
		TenantID: tenantID,
		Quantity: 500,
		Currency: billing.UZS,
		Gateway:  billing.Octo,
		Details:  details.NewOctoDetails(shopTransactionID, details.OctoWithAutoCapture(true)),
	}
}

func (h *rotationHarness) createOcto(ctx context.Context, t *testing.T, tenantID uuid.UUID, shopTransactionID string) billing.Transaction {
	t.Helper()
	tx, err := h.service.Create(ctx, octoCommand(tenantID, shopTransactionID))
	require.NoError(t, err)
	return tx
}

// fakeOcto answers Octo's prepare_payment with a payment uuid derived from the shop transaction id and
// records which shop, with which secret, each prepare was sent to.
type fakeOcto struct {
	server *httptest.Server
	mu     sync.Mutex
	calls  []string
	// onPrepare runs while a prepare of shop_transaction_id is in flight, before Octo answers it.
	onPrepare map[string]func()
}

func (f *fakeOcto) duringPrepare(shopTransactionID string, fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onPrepare[shopTransactionID] = fn
}

func newFakeOcto(t *testing.T) *fakeOcto {
	t.Helper()
	f := &fakeOcto{onPrepare: map[string]func(){}}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ShopID            int32    `json:"octo_shop_id"`
			Secret            string   `json:"octo_secret"`
			ShopTransactionID string   `json:"shop_transaction_id"`
			TotalSum          *float64 `json:"total_sum"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		// A status check is the same endpoint without an amount; only prepares are recorded.
		if req.TotalSum != nil {
			f.mu.Lock()
			f.calls = append(f.calls, fmt.Sprintf("%d %s %s", req.ShopID, req.ShopTransactionID, req.Secret))
			hook := f.onPrepare[req.ShopTransactionID]
			delete(f.onPrepare, req.ShopTransactionID)
			f.mu.Unlock()
			if hook != nil {
				hook()
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": 0,
			"data": map[string]any{
				"shop_transaction_id": req.ShopTransactionID,
				"octo_payment_UUID":   "uuid-" + req.ShopTransactionID,
				"status":              "created",
				"octo_pay_url":        "https://pay.octo.test/" + req.ShopTransactionID,
				"refunded_sum":        0,
				"total_sum":           500,
			},
		})
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeOcto) prepared() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func putPayme(t *testing.T, src *credentials.MemorySource, tenantID uuid.UUID, connectionID, merchantID, key string) billing.MerchantCredentials {
	t.Helper()
	c, err := src.Put(tenantID, billing.Payme, connectionID, billing.MerchantCredentials{
		Payme: &billing.PaymeCredentials{MerchantID: merchantID, SecretKey: key},
	})
	require.NoError(t, err)
	return c
}

func putClick(t *testing.T, src *credentials.MemorySource, tenantID uuid.UUID, connectionID string, serviceID, merchantUserID int64, key string) billing.MerchantCredentials {
	t.Helper()
	c, err := src.Put(tenantID, billing.Click, connectionID, billing.MerchantCredentials{
		Click: &billing.ClickCredentials{ServiceID: serviceID, MerchantID: serviceID * 10, MerchantUserID: merchantUserID, SecretKey: key},
	})
	require.NoError(t, err)
	return c
}

func putOcto(t *testing.T, src *credentials.MemorySource, tenantID uuid.UUID, connectionID string, shopID int32, hash string) billing.MerchantCredentials {
	t.Helper()
	c, err := src.Put(tenantID, billing.Octo, connectionID, billing.MerchantCredentials{
		Octo: &billing.OctoCredentials{ShopID: shopID, Secret: "secret-" + hash, SecretHash: hash},
	})
	require.NoError(t, err)
	return c
}

func paymeDetails(t *testing.T, tx billing.Transaction) details.PaymeDetails {
	t.Helper()
	d, ok := tx.Details().(details.PaymeDetails)
	require.True(t, ok)
	return d
}

func clickDetails(t *testing.T, tx billing.Transaction) details.ClickDetails {
	t.Helper()
	d, ok := tx.Details().(details.ClickDetails)
	require.True(t, ok)
	return d
}

// paymeLinkMerchant decodes the merchant id ("m") of a Payme checkout link.
func paymeLinkMerchant(t *testing.T, tx billing.Transaction) string {
	t.Helper()
	link := paymeDetails(t, tx).Link()
	raw, err := base64.StdEncoding.DecodeString(link[strings.LastIndex(link, "/")+1:])
	require.NoError(t, err)
	for _, pair := range strings.Split(string(raw), ";") {
		if v, ok := strings.CutPrefix(pair, "m="); ok {
			return v
		}
	}
	t.Fatalf("link %q has no merchant", link)
	return ""
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s)) //nolint:gosec // Click's signature algorithm
	return hex.EncodeToString(sum[:])
}

// memoryRepo is a billing.Repository over the persistence mappers: details are matched as the database
// matches them (by their JSON), and a stored merchant binding is never rewritten, as in the table.
type memoryRepo struct {
	mu    sync.Mutex
	order []uuid.UUID
	rows  map[uuid.UUID]billing.Transaction
	// failProvided fails the next save of a payment whose provider call completed: the provider accepted
	// the call and its result is lost.
	failProvided bool
	// operations maps a provider operation to its payment; leases holds the token of the attempt holding a
	// pending one.
	operations map[string]uuid.UUID
	leases     map[uuid.UUID]uuid.UUID
}

func operationKey(t billing.Transaction, key string) string {
	return t.TenantID().String() + "/" + string(t.Gateway()) + "/" + key
}

// ClaimOperation is billing.OperationStore in memory: the claim survives whatever happens to the caller.
func (r *memoryRepo) ClaimOperation(ctx context.Context, t billing.Transaction, key string, _ time.Duration,
	bind func(context.Context) (billing.MerchantBinding, error)) (billing.OperationClaim, error) {
	r.mu.Lock()
	id, found := r.operations[operationKey(t, key)]
	_, leased := r.leases[id]
	r.mu.Unlock()
	token := uuid.New()
	if found {
		stored := r.get(id)
		if stored.Amount().Quantity() != t.Amount().Quantity() || stored.Amount().Currency() != t.Amount().Currency() {
			return billing.OperationClaim{}, billing.ErrOperationMismatch
		}
	}
	switch {
	case found && providerDone(r.get(id)):
		return billing.OperationClaim{Transaction: r.get(id), Settled: true}, nil
	case found && leased:
		return billing.OperationClaim{}, billing.ErrOperationInProgress
	case found:
		stored := r.get(id)
		r.mu.Lock()
		r.leases[id] = token
		r.mu.Unlock()
		return billing.OperationClaim{Transaction: stored, Token: token}, nil
	}
	binding, err := bind(ctx)
	if err != nil {
		return billing.OperationClaim{}, err
	}
	saved, err := r.Save(ctx, t.SetMerchant(binding))
	if err != nil {
		return billing.OperationClaim{}, err
	}
	r.mu.Lock()
	r.operations[operationKey(t, key)] = saved.ID()
	r.leases[saved.ID()] = token
	r.mu.Unlock()
	return billing.OperationClaim{Transaction: saved, Token: token}, nil
}

func providerDone(t billing.Transaction) bool {
	op, ok := t.Details().(billing.ProviderOperation)
	return !ok || op.ProviderDone()
}

func (r *memoryRepo) ReleaseOperation(_ context.Context, id, token uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.leases[id] == token {
		delete(r.leases, id)
	}
	return nil
}

func (r *memoryRepo) SettleProviderResult(ctx context.Context, t billing.Transaction, token uuid.UUID) (billing.Transaction, error) {
	stored := r.get(t.ID())
	if providerDone(stored) || stored.Status() != billing.Created {
		return stored, nil
	}
	r.mu.Lock()
	held, ok := r.leases[t.ID()]
	r.mu.Unlock()
	if !ok || held != token {
		return nil, billing.ErrOperationInProgress
	}
	return r.Save(ctx, t)
}

var _ billing.OperationStore = (*memoryRepo)(nil)

func (r *memoryRepo) failProvidedSave() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.failProvided = true
}

// MerchantAccounts lists accounts per company like the repository: the newest binding of each account.
func (r *memoryRepo) MerchantAccounts(_ context.Context, gateway billing.Gateway) ([]billing.MerchantAccount, error) {
	newest := map[merchantOf]billing.MerchantAccount{}
	var order []merchantOf
	for _, tx := range r.all() {
		if tx.Gateway() != gateway {
			continue
		}
		key := accountOf(tx)
		if key.account == "" {
			continue
		}
		current, seen := newest[key]
		if !seen {
			order = append(order, key)
		}
		if !seen || tx.Merchant().Version > current.Binding.Version {
			newest[key] = billing.MerchantAccount{TenantID: key.tenantID, Binding: tx.Merchant(), Account: key.account}
		}
	}
	out := make([]billing.MerchantAccount, 0, len(order))
	for _, key := range order {
		out = append(out, newest[key])
	}
	return out, nil
}

func newMemoryRepo() *memoryRepo {
	return &memoryRepo{rows: map[uuid.UUID]billing.Transaction{}, operations: map[string]uuid.UUID{}, leases: map[uuid.UUID]uuid.UUID{}}
}

var _ billing.Repository = (*memoryRepo)(nil)

func (r *memoryRepo) get(id uuid.UUID) billing.Transaction {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.rows[id]
}

func (r *memoryRepo) all() []billing.Transaction {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]billing.Transaction, 0, len(r.order))
	for _, id := range r.order {
		out = append(out, r.rows[id])
	}
	return out
}

func (r *memoryRepo) Count(context.Context, *billing.FindParams) (int64, error) {
	return int64(len(r.all())), nil
}

func (r *memoryRepo) GetPaginated(context.Context, *billing.FindParams) ([]billing.Transaction, error) {
	return r.all(), nil
}

func (r *memoryRepo) GetByID(_ context.Context, id uuid.UUID) (billing.Transaction, error) {
	if tx := r.get(id); tx != nil {
		return tx, nil
	}
	return nil, persistence.ErrTransactionNotFound
}

func (r *memoryRepo) GetByIDForUpdate(ctx context.Context, id uuid.UUID) (billing.Transaction, error) {
	return r.GetByID(ctx, id)
}

func (r *memoryRepo) GetAll(context.Context) ([]billing.Transaction, error) {
	return r.all(), nil
}

func (r *memoryRepo) Delete(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.rows, id)
	return nil
}

func (r *memoryRepo) Save(_ context.Context, tx billing.Transaction) (billing.Transaction, error) {
	row, err := persistence.ToDBTransaction(tx)
	if err != nil {
		return nil, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if op, ok := tx.Details().(billing.ProviderOperation); ok && r.failProvided && op.ProviderDone() {
		r.failProvided = false
		return nil, errors.New("save failed")
	}
	id := tx.ID()
	if id == uuid.Nil {
		id = uuid.New()
		r.order = append(r.order, id)
	} else if existing, ok := r.rows[id]; ok && !existing.Merchant().IsZero() {
		binding := existing.Merchant()
		version := int32(binding.Version)
		row.MerchantConnectionID, row.MerchantCredentialsVersion, row.MerchantAccount = &binding.ConnectionID, &version, &binding.Account
	} else if !ok {
		return nil, errors.New("update of a transaction that is not stored")
	}
	row.ID = id.String()
	saved, err := persistence.ToDomainTransaction(row)
	if err != nil {
		return nil, err
	}
	r.rows[id] = saved
	if providerDone(saved) {
		delete(r.leases, id)
	}
	return saved, nil
}

func (r *memoryRepo) GetByDetailsFields(_ context.Context, gateway billing.Gateway, filters []billing.DetailsFieldFilter) ([]billing.Transaction, error) {
	var out []billing.Transaction
	for _, tx := range r.all() {
		if tx.Gateway() != gateway {
			continue
		}
		raw, err := persistence.ToDBDetails(tx.Details())
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, err
		}
		if matchesAll(doc, filters) {
			out = append(out, tx)
		}
	}
	return out, nil
}

func matchesAll(doc map[string]any, filters []billing.DetailsFieldFilter) bool {
	for _, f := range filters {
		var value any = doc
		for _, segment := range f.Path {
			m, ok := value.(map[string]any)
			if !ok {
				return false
			}
			value = m[segment]
		}
		switch f.Operator {
		case billing.OpEqual:
			if fmt.Sprint(value) != fmt.Sprint(f.Value) {
				return false
			}
		case billing.OpBetween:
			bounds, _ := f.Value.([2]any)
			n, ok := value.(float64)
			if !ok || n < toFloat(bounds[0]) || n > toFloat(bounds[1]) {
				return false
			}
		case billing.OpGreater, billing.OpLess, billing.OpGTE, billing.OpLTE:
			return false
		default:
			return false
		}
	}
	return true
}

func toFloat(v any) float64 {
	f, _ := strconv.ParseFloat(fmt.Sprint(v), 64)
	return f
}

// outageSource fails reads of one company; others are served from the wrapped source.
type outageSource struct {
	billing.CredentialsSource
	down uuid.UUID
}

func (s outageSource) Version(ctx context.Context, tenantID uuid.UUID, gateway billing.Gateway, connectionID string, version int) (billing.MerchantCredentials, error) {
	if tenantID == s.down {
		return billing.MerchantCredentials{}, billing.ErrCredentialsUnavailable
	}
	return s.CredentialsSource.Version(ctx, tenantID, gateway, connectionID, version)
}

// When one candidate's credentials cannot be read, the request is answered as an outage even though another
// candidate matched: the unread one may be the payment the request is about.
func TestMerchantRotation_OutageOfOneCandidateIsASystemError(t *testing.T) {
	t.Parallel()

	src := credentials.NewMemorySource()
	putPayme(t, src, companyA, "payme-a", "merchant-a", "key-a1")
	putPayme(t, src, companyB, "payme-b", "merchant-b", "key-b1")
	putClick(t, src, companyA, "click-a", 101, 501, "click-key-a1")
	putClick(t, src, companyB, "click-b", 101, 501, "click-key-a1")

	h := newRotationHarness(t, src)
	ctx, _ := newOutboxCtx()
	h.createPayme(ctx, t, companyA, "order-1")
	h.createPayme(ctx, t, companyB, "order-1")
	h.createClick(ctx, t, companyA, "sale-1")
	h.createClick(ctx, t, companyB, "sale-1")

	down := rebindHarness(t, outageSource{CredentialsSource: src, down: companyB}, h.repo)

	res := down.payme(ctx, t, "key-a1", "CheckPerformTransaction", map[string]any{"amount": 12500, "account": map[string]any{"order_id": "order-1"}})
	require.NotNil(t, res.Error)
	assert.Equal(t, paymeapi.InternalSystemError().Code, res.Error.Code)

	res = down.payme(ctx, t, "key-a1", "GetStatement", map[string]any{"from": 0, "to": 10})
	require.NotNil(t, res.Error, "a statement is never answered incomplete")
	assert.Equal(t, paymeapi.InternalSystemError().Code, res.Error.Code)

	assert.Equal(t, http.StatusServiceUnavailable, down.clickPrepare(ctx, t, 101, "click-key-a1", 9001, "sale-1", 1000))
}

// rebindHarness builds a harness over src that shares repo with another harness.
func rebindHarness(t *testing.T, src billing.CredentialsSource, repo *memoryRepo) *rotationHarness {
	t.Helper()
	h := newRotationHarness(t, src)
	resolver := billing.NewCredentialsResolver(src)
	service := services.NewBillingService(repo, nil, noopEventBus{}, services.WithCredentials(resolver))
	h.repo, h.service = repo, service
	h.click = &ClickController{billingService: service}
	h.octo = &OctoController{billingService: service, logTransport: h.octo.logTransport}
	paymeCtrl := h.paymeController()
	h.payme = func(ctx context.Context, t *testing.T, key, method string, params map[string]any) paymeResult {
		t.Helper()
		return h.paymeWith(ctx, t, paymeCtrl, key, method, params)
	}
	return h
}
