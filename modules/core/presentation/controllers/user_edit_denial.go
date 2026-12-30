package controllers

import (
	"github.com/iota-uz/iota-sdk/modules/core/domain/aggregates/user"
	"github.com/iota-uz/iota-sdk/modules/core/presentation/viewmodels"
	"github.com/iota-uz/iota-sdk/modules/core/services"
)

// UserDenialExplainer is an optional addition to UserManagePolicy: with it a
// realtime row names the reason a user cannot be edited, as the HTTP list does.
type UserDenialExplainer interface {
	ExplainUserDenial(actor user.User, target user.User) *services.UserManageDenial
}

func userEditDenial(denial *services.UserManageDenial) *viewmodels.UserEditDenial {
	if denial == nil {
		return nil
	}
	return &viewmodels.UserEditDenial{
		Reason:             string(denial.Reason),
		MissingPermissions: permissionNames(denial.Missing),
	}
}
