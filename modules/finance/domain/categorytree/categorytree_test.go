package categorytree_test

import (
	"testing"

	"github.com/google/uuid"
	category "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/expense_category"
	paymentcategory "github.com/iota-uz/iota-sdk/modules/finance/domain/aggregates/payment_category"
	"github.com/iota-uz/iota-sdk/modules/finance/domain/categorytree"
	"github.com/stretchr/testify/require"
)

func TestValidateParent(t *testing.T) {
	id, rootID, tenantID := uuid.New(), uuid.New(), uuid.New()
	root := category.New("Office", category.WithID(rootID), category.WithTenantID(tenantID))

	tests := []struct {
		name        string
		parent      categorytree.Category
		hasChildren bool
		want        error
	}{
		{name: "clear", hasChildren: true},
		{name: "root", parent: root},
		{name: "self", parent: category.New("Self", category.WithID(id), category.WithTenantID(tenantID)), want: categorytree.ErrInvalidParent},
		{name: "third level", parent: category.New("Rent", category.WithParentID(rootID), category.WithTenantID(tenantID)), want: categorytree.ErrInvalidParent},
		{name: "different tenant", parent: paymentcategory.New("Services", paymentcategory.WithTenantID(uuid.New())), want: categorytree.ErrInvalidParent},
		{name: "move parent", parent: root, hasChildren: true, want: categorytree.ErrHasChildren},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := categorytree.ValidateParent(id, tenantID, tt.hasChildren, tt.parent)
			if tt.want == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tt.want)
			}
		})
	}
}

func TestValidateDelete(t *testing.T) {
	require.NoError(t, categorytree.ValidateDelete(paymentcategory.New("Services")))
	require.ErrorIs(t, categorytree.ValidateDelete(paymentcategory.New("Services", paymentcategory.WithHierarchyDetails("", true))), categorytree.ErrHasChildren)
}
