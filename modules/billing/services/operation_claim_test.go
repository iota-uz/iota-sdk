package services_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/credentials"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/persistence"
	"github.com/iota-uz/iota-sdk/modules/billing/services"
	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/eventbus"
)

// recordingOcto stands in for Octo: it records the shop each prepare goes to and answers a payment uuid.
type recordingOcto struct {
	mu    sync.Mutex
	shops []string
}

func (p *recordingOcto) Gateway() billing.Gateway { return billing.Octo }

func (p *recordingOcto) Create(_ context.Context, t billing.Transaction) (billing.Transaction, error) {
	p.mu.Lock()
	p.shops = append(p.shops, t.Merchant().Account)
	p.mu.Unlock()
	d := t.Details().(details.OctoDetails)
	return t.SetDetails(d.SetOctoPaymentUUID("uuid-" + d.ShopTransactionID())), nil
}

func (p *recordingOcto) Cancel(_ context.Context, t billing.Transaction) (billing.Transaction, error) {
	return t, nil
}

func (p *recordingOcto) Refund(_ context.Context, t billing.Transaction, _ float64) (billing.Transaction, error) {
	return t, nil
}

func (p *recordingOcto) prepared() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.shops...)
}

func putShop(t *testing.T, src *credentials.MemorySource, tenantID uuid.UUID, shopID int32) {
	t.Helper()
	_, err := src.Put(tenantID, billing.Octo, "octo", billing.MerchantCredentials{
		Octo: &billing.OctoCredentials{ShopID: shopID, Secret: "secret", SecretHash: "hash"},
	})
	require.NoError(t, err)
}

// The binding of a payment is committed before Octo is called, so a caller transaction that rolls back
// after Octo accepted the prepare cannot lose it: the retry, after a rotation to another shop, goes to the
// shop the payment was bound to — on PostgreSQL, with a real rollback.
func TestBillingService_Create_BindingSurvivesCallerRollback(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	f.CommitTx(t) // the company must exist for the claim's own transaction

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	src := credentials.NewMemorySource()
	putShop(t, src, tenant, 22)
	octo := &recordingOcto{}
	repo := persistence.NewBillingRepository()
	const lease = 500 * time.Millisecond
	svc := services.NewBillingService(repo, []billing.Provider{octo}, eventbus.NewEventPublisher(logrus.New()),
		services.WithCredentials(billing.NewCredentialsResolver(src)), services.WithOperationLease(lease))

	shopTx := "rollback-" + uuid.NewString()
	command := func() *services.CreateTransactionCommand {
		return &services.CreateTransactionCommand{
			TenantID: tenant, Quantity: 500, Currency: billing.UZS, Gateway: billing.Octo,
			Details: details.NewOctoDetails(shopTx),
		}
	}

	// Inside the caller's transaction: Octo accepts, then the caller rolls back.
	_, err = svc.Create(f.Ctx, command())
	require.NoError(t, err)
	f.FreshTx(t)

	stored, err := repo.GetByDetailsFields(f.Ctx, billing.Octo, []billing.DetailsFieldFilter{
		{Path: []string{"shop_transaction_id"}, Operator: billing.OpEqual, Value: shopTx},
	})
	require.NoError(t, err)
	require.Len(t, stored, 1, "the claimed payment outlives the rollback")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo", Version: 1, Account: "22"}, stored[0].Merchant())
	assert.Empty(t, stored[0].Details().(details.OctoDetails).OctoPaymentUUID(), "the prepare's result was rolled back")

	// The company moves to shop 33. While the first attempt's lease runs, a retry does not call Octo.
	putShop(t, src, tenant, 33)
	_, err = svc.Create(f.Ctx, command())
	require.ErrorIs(t, err, billing.ErrOperationInProgress)

	time.Sleep(lease + 100*time.Millisecond)
	retried, err := svc.Create(f.Ctx, command())
	require.NoError(t, err)
	assert.Equal(t, stored[0].ID(), retried.ID(), "the retry resumes the claimed payment")
	assert.Equal(t, billing.MerchantBinding{ConnectionID: "octo", Version: 1, Account: "22"}, retried.Merchant())
	assert.Equal(t, []string{"22", "22"}, octo.prepared(), "both prepares went to the shop the payment is bound to")

	// Once the result is saved the operation is settled: a new payment opens in the current shop.
	f.CommitTx(t)
	fresh, err := svc.Create(f.Ctx, &services.CreateTransactionCommand{
		TenantID: tenant, Quantity: 500, Currency: billing.UZS, Gateway: billing.Octo,
		Details: details.NewOctoDetails("fresh-" + uuid.NewString()),
	})
	require.NoError(t, err)
	assert.Equal(t, "33", fresh.Merchant().Account)
}

// Concurrent attempts of one operation share one claim: exactly one of them may call the provider.
func TestBillingRepository_ClaimOperationAdmitsOneAttempt(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	f.CommitTx(t)

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)
	repo := persistence.NewBillingRepository()
	key := "concurrent-" + uuid.NewString()
	ctx := composables.WithTenantID(composables.WithPool(context.Background(), f.Pool), tenant)

	results := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := repo.ClaimOperation(ctx,
				billing.New(500, billing.UZS, billing.Octo, details.NewOctoDetails(key), billing.WithTenantID(tenant)),
				key, time.Minute,
				func(context.Context) (billing.MerchantBinding, error) {
					// Attempts on either side of a rotation propose different shops.
					return billing.MerchantBinding{ConnectionID: "octo", Version: 1 + i%2, Account: []string{"22", "33"}[i%2]}, nil
				})
			results <- err
		}(i)
	}
	wg.Wait()
	close(results)

	won := 0
	for err := range results {
		if err == nil {
			won++
			continue
		}
		require.ErrorIs(t, err, billing.ErrOperationInProgress)
	}
	assert.Equal(t, 1, won, "one attempt holds the operation")

	rows, err := repo.GetByDetailsFields(f.Ctx, billing.Octo, []billing.DetailsFieldFilter{
		{Path: []string{"shop_transaction_id"}, Operator: billing.OpEqual, Value: key},
	})
	require.NoError(t, err)
	require.Len(t, rows, 1, "one payment, one binding")
}
