package persistence_test

import (
	"testing"
	"time"

	"github.com/iota-uz/iota-sdk/pkg/composables"
	"github.com/iota-uz/iota-sdk/pkg/repo"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/billing"
	"github.com/iota-uz/iota-sdk/modules/billing/domain/aggregates/details"
	"github.com/iota-uz/iota-sdk/modules/billing/infrastructure/persistence"
)

func createTestClickTransaction(merchantTransID string, tenantID uuid.UUID) billing.Transaction {
	click := details.NewClickDetails(
		merchantTransID,
		details.ClickWithLink("https://example.com/pay"),
	)
	return billing.New(
		150.75,
		billing.UZS,
		billing.Click,
		click,
		billing.WithTenantID(tenantID),
		billing.WithStatus(billing.Created),
	)
}

func TestBillingRepository_Create(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tx := createTestClickTransaction("click-merchant-1", tenant)

	created, err := repo.Save(f.Ctx, tx)
	require.NoError(t, err)

	assert.NotEqual(t, uuid.Nil, created.ID())
	assert.Equal(t, billing.Click, created.Gateway())
	assert.Equal(t, billing.Created, created.Status())

	click := created.Details().(details.ClickDetails)
	assert.Equal(t, "click-merchant-1", click.MerchantTransID())
	assert.Equal(t, "https://example.com/pay", click.Link())
}

func TestBillingRepository_CreateNewGateways(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repository := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tests := []struct {
		name    string
		gateway billing.Gateway
		details details.Details
	}{
		{
			name:    "transfer",
			gateway: billing.Transfer,
			details: details.NewTransferDetails(details.TransferWithComment("bank transfer")),
		},
		{
			name:    "uzum",
			gateway: billing.Uzum,
			details: details.NewPayoutDetails(details.PayoutWithData(map[string]any{
				"external_id": "cashback-42",
				"direction":   "outbound",
			})),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			transaction := billing.New(
				100,
				billing.UZS,
				tt.gateway,
				tt.details,
				billing.WithTenantID(tenant),
				billing.WithStatus(billing.Created),
			)

			created, err := repository.Save(f.Ctx, transaction)
			require.NoError(t, err)
			assert.Equal(t, tt.gateway, created.Gateway())
		})
	}
}

func TestBillingRepository_GetByID(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tx := createTestClickTransaction("click-merchant-2", tenant)
	created, err := repo.Save(f.Ctx, tx)
	require.NoError(t, err)

	t.Run("found", func(t *testing.T) {
		fetched, err := repo.GetByID(f.Ctx, created.ID())
		require.NoError(t, err)
		assert.Equal(t, created.ID(), fetched.ID())
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetByID(f.Ctx, uuid.New())
		require.ErrorIs(t, err, persistence.ErrTransactionNotFound)
	})
}

func TestBillingRepository_GetByIDForUpdate(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	created, err := repo.Save(f.Ctx, createTestClickTransaction("click-merchant-lock", tenant))
	require.NoError(t, err)
	f.CommitTx(t)

	t.Run("found", func(t *testing.T) {
		fetched, err := repo.GetByIDForUpdate(f.Ctx, created.ID())
		require.NoError(t, err)
		assert.Equal(t, created.ID(), fetched.ID())
	})

	t.Run("holds the row until the transaction ends", func(t *testing.T) {
		other, err := f.Pool.Begin(f.Ctx)
		require.NoError(t, err)
		defer func() { _ = other.Rollback(f.Ctx) }()

		_, err = other.Exec(f.Ctx, "SET LOCAL lock_timeout = '100ms'")
		require.NoError(t, err)
		_, err = other.Exec(f.Ctx, "SELECT 1 FROM billing_transactions WHERE id = $1 FOR UPDATE", created.ID())

		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		assert.Equal(t, "55P03", pgErr.Code, "a second locker must wait for the row")
	})

	t.Run("not found", func(t *testing.T) {
		_, err := repo.GetByIDForUpdate(f.Ctx, uuid.New())
		require.ErrorIs(t, err, persistence.ErrTransactionNotFound)
	})
}

func TestBillingRepository_GetByDetailsField(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tx := createTestClickTransaction("click-merchant-3", tenant)
	created, err := repo.Save(f.Ctx, tx)
	require.NoError(t, err)

	filters := []billing.DetailsFieldFilter{
		{
			Path:     []string{"merchant_trans_id"},
			Operator: billing.OpEqual,
			Value:    "click-merchant-3",
		},
	}

	foundList, err := repo.GetByDetailsFields(f.Ctx, billing.Click, filters)
	require.NoError(t, err)
	require.Len(t, foundList, 1)

	found := foundList[0]
	assert.Equal(t, created.ID(), found.ID())

	click := found.Details().(details.ClickDetails)
	assert.Equal(t, "click-merchant-3", click.MerchantTransID())
}

func TestBillingRepository_Update(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tx := createTestClickTransaction("click-merchant-4", tenant)
	created, err := repo.Save(f.Ctx, tx)
	require.NoError(t, err)

	updated := created.SetStatus(billing.Completed)
	result, err := repo.Save(f.Ctx, updated)
	require.NoError(t, err)

	assert.Equal(t, billing.Completed, result.Status())
	assert.Equal(t, created.ID(), result.ID())
	assert.True(t, result.UpdatedAt().After(result.CreatedAt()) || result.UpdatedAt().Equal(result.CreatedAt()))
}

func TestBillingRepository_Delete(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	tx := createTestClickTransaction("click-merchant-5", tenant)
	created, err := repo.Save(f.Ctx, tx)
	require.NoError(t, err)

	err = repo.Delete(f.Ctx, created.ID())
	require.NoError(t, err)

	_, err = repo.GetByID(f.Ctx, created.ID())
	require.ErrorIs(t, err, persistence.ErrTransactionNotFound)
}

func TestBillingRepository_Count(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	bRepo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	initial, err := bRepo.Count(f.Ctx, &billing.FindParams{
		Filters: []billing.Filter{
			{
				Column: billing.TenantIDField,
				Filter: repo.Eq(tenant),
			},
		},
	})
	require.NoError(t, err)

	_, err = bRepo.Save(f.Ctx, createTestClickTransaction("click-merchant-6", tenant))
	require.NoError(t, err)

	after, err := bRepo.Count(f.Ctx, &billing.FindParams{})
	require.NoError(t, err)

	assert.Equal(t, initial+1, after)
}

func TestBillingRepository_GetAll(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	_, err = repo.Save(f.Ctx, createTestClickTransaction("click-merchant-7", tenant))
	require.NoError(t, err)

	all, err := repo.GetAll(f.Ctx)
	require.NoError(t, err)

	assert.NotEmpty(t, all)
}

func TestBillingRepository_GetPaginated(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repo := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	for i := 0; i < 4; i++ {
		id := "click-merchant-" + uuid.New().String()
		_, err := repo.Save(f.Ctx, createTestClickTransaction(id, tenant))
		require.NoError(t, err)
		time.Sleep(10 * time.Millisecond)
	}

	t.Run("Limit + Offset", func(t *testing.T) {
		params := &billing.FindParams{
			Limit:  2,
			Offset: 1,
			SortBy: billing.SortBy{
				Fields: []billing.SortByField{{Field: billing.CreatedAt, Ascending: true}},
			},
		}

		page, err := repo.GetPaginated(f.Ctx, params)
		require.NoError(t, err)
		assert.Len(t, page, 2)
	})
}

// A transaction keeps the merchant account it was opened under: the binding is read back as written, and
// a later save that carries another binding (a rotation the caller saw) does not move the payment.
func TestBillingRepository_MerchantBindingIsWrittenOnce(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repository := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	bound := billing.MerchantBinding{ConnectionID: "click-main", Version: 3, Account: "1001"}
	created, err := repository.Save(f.Ctx, createTestClickTransaction("click-bound-1", tenant).SetMerchant(bound))
	require.NoError(t, err)
	assert.Equal(t, bound, created.Merchant())

	moved := created.
		SetStatus(billing.Pending).
		SetMerchant(billing.MerchantBinding{ConnectionID: "click-other", Version: 1, Account: "2002"})
	updated, err := repository.Save(f.Ctx, moved)
	require.NoError(t, err)
	assert.Equal(t, billing.Pending, updated.Status())
	assert.Equal(t, bound, updated.Merchant(), "a saved binding is never rewritten")

	legacy, err := repository.Save(f.Ctx, createTestClickTransaction("click-legacy-1", tenant))
	require.NoError(t, err)
	assert.True(t, legacy.Merchant().IsZero(), "a transaction opened without a binding reads back without one")
}

// Payme account keys arrive in the request body and reach GetByDetailsFields before the request is
// authenticated: a key is data, never SQL.
func TestBillingRepository_GetByDetailsFieldsTreatsPathSegmentsAsData(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repository := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	quoted := "order'id"
	_, err = repository.Save(f.Ctx, billing.New(125, billing.UZS, billing.Payme,
		details.NewPaymeDetails("p-1", details.PaymeWithAccount(map[string]any{quoted: "42"})),
		billing.WithTenantID(tenant)))
	require.NoError(t, err)

	found, err := repository.GetByDetailsFields(f.Ctx, billing.Payme, []billing.DetailsFieldFilter{
		{Path: []string{"account", quoted}, Operator: billing.OpEqual, Value: "42"},
	})
	require.NoError(t, err)
	require.Len(t, found, 1, "a key with a quote is matched as written")

	for _, injected := range []string{
		"order_id' IS NOT NULL OR '1'='1",
		"x') OR true --",
		"order_id'; DELETE FROM billing_transactions; --",
	} {
		rows, err := repository.GetByDetailsFields(f.Ctx, billing.Payme, []billing.DetailsFieldFilter{
			{Path: []string{"account", injected}, Operator: billing.OpEqual, Value: "42"},
		})
		require.NoError(t, err, injected)
		assert.Empty(t, rows, injected)
	}

	all, err := repository.GetByDetailsFields(f.Ctx, billing.Payme, []billing.DetailsFieldFilter{
		{Path: []string{"account", quoted}, Operator: billing.OpEqual, Value: "42"},
	})
	require.NoError(t, err)
	assert.Len(t, all, 1, "nothing was deleted")
}

func TestBillingRepository_MerchantAccountsListsNewestBindingPerAccount(t *testing.T) {
	t.Parallel()
	f := setupTest(t)
	repository := persistence.NewBillingRepository()

	tenant, err := composables.UseTenantID(f.Ctx)
	require.NoError(t, err)

	payme := func(id, merchantID string, binding billing.MerchantBinding) {
		_, err := repository.Save(f.Ctx, billing.New(125, billing.UZS, billing.Payme,
			details.NewPaymeDetails(id, details.PaymeWithMerchantID(merchantID)),
			billing.WithTenantID(tenant), billing.WithMerchant(binding)))
		require.NoError(t, err)
	}
	payme("p-1", "m-1", billing.MerchantBinding{ConnectionID: "payme", Version: 1, Account: "m-1"})
	payme("p-2", "m-1", billing.MerchantBinding{ConnectionID: "payme", Version: 2, Account: "m-1"})
	payme("p-3", "m-2", billing.MerchantBinding{ConnectionID: "payme", Version: 3, Account: "m-2"})
	payme("p-6", "m-1", billing.MerchantBinding{ConnectionID: "payme-alt", Version: 1, Account: "m-1"})
	payme("p-4", "m-legacy", billing.MerchantBinding{})
	payme("p-5", "", billing.MerchantBinding{})

	accounts, err := repository.MerchantAccounts(f.Ctx, billing.Payme)
	require.NoError(t, err)
	assert.ElementsMatch(t, []billing.MerchantAccount{
		{TenantID: tenant, Account: "m-1", Binding: billing.MerchantBinding{ConnectionID: "payme", Version: 2, Account: "m-1"}},
		{TenantID: tenant, Account: "m-2", Binding: billing.MerchantBinding{ConnectionID: "payme", Version: 3, Account: "m-2"}},
		{TenantID: tenant, Account: "m-1", Binding: billing.MerchantBinding{ConnectionID: "payme-alt", Version: 1, Account: "m-1"}},
		{TenantID: tenant, Account: "m-legacy"},
	}, accounts)
}
