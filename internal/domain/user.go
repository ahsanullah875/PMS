package domain

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Role groups permissions. Admin and cashier exist initially.
type Role string

const (
	RoleAdmin      Role = "admin"
	RolePharmacist Role = "pharmacist"
	RoleCashier    Role = "cashier"
)

// Permission names one thing a user may be allowed to do.
type Permission string

const (
	PermMedicinesView    Permission = "medicines.view"
	PermMedicinesManage  Permission = "medicines.manage"
	PermInventoryView    Permission = "inventory.view"
	PermInventoryManage  Permission = "inventory.manage" // adjustments, quarantine release, recalls
	PermSuppliersManage  Permission = "suppliers.manage"
	PermPurchasesManage  Permission = "purchases.manage"
	PermSalesCreate      Permission = "sales.create"
	PermSalesViewOwn     Permission = "sales.view_own"
	PermSalesViewAll     Permission = "sales.view_all"
	PermReturnsProcess   Permission = "returns.process"
	PermDiscountLarge    Permission = "sales.discount_unlimited"
	PermReportsView      Permission = "reports.view"
	PermUsersManage      Permission = "users.manage"
	PermSettingsManage   Permission = "settings.manage"
	PermBackupManage     Permission = "backup.manage"
	PermAuditView        Permission = "audit.view"
	PermCustomersView    Permission = "customers.view"
	PermCustomersManage  Permission = "customers.manage"
	PermCustomerPayments Permission = "customers.payments"
	PermExpensesManage   Permission = "expenses.manage"
	PermCashManage       Permission = "cash.manage"
)

var rolePermissions = map[Role][]Permission{
	RoleAdmin: {
		PermMedicinesView, PermMedicinesManage, PermInventoryView, PermInventoryManage,
		PermSuppliersManage, PermPurchasesManage, PermSalesCreate, PermSalesViewOwn,
		PermSalesViewAll, PermReturnsProcess, PermDiscountLarge, PermReportsView,
		PermUsersManage, PermSettingsManage, PermBackupManage, PermAuditView,
		PermCustomersView, PermCustomersManage, PermCustomerPayments, PermExpensesManage, PermCashManage,
	},
	RolePharmacist: {
		PermMedicinesView, PermMedicinesManage, PermInventoryView, PermInventoryManage,
		PermSuppliersManage, PermPurchasesManage, PermSalesCreate, PermSalesViewOwn,
		PermSalesViewAll, PermReturnsProcess, PermReportsView, PermCustomersView,
		PermCustomersManage, PermCustomerPayments, PermCashManage,
	},
	RoleCashier: {
		PermMedicinesView, PermInventoryView, PermSalesCreate, PermSalesViewOwn,
		PermCustomersView, PermCustomerPayments, PermCashManage,
	},
}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { _, ok := rolePermissions[r]; return ok }

// Can reports whether the role includes the permission.
func (r Role) Can(p Permission) bool {
	for _, x := range rolePermissions[r] {
		if x == p {
			return true
		}
	}
	return false
}

// Permissions returns the permissions held by r. The returned slice can be
// modified without changing the role's permission policy.
func (r Role) Permissions() []Permission {
	return append([]Permission(nil), rolePermissions[r]...)
}

// User is someone who can log in.
type User struct {
	ID           int64
	Username     string
	FullName     string
	PasswordHash string // bcrypt hash; the password itself is never stored
	Role         Role
	Active       bool
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  time.Time
}

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{3,30}$`)

// ValidateUsername allows letters, digits, dot, underscore and dash.
func ValidateUsername(name string) error {
	if !usernameRE.MatchString(strings.TrimSpace(name)) {
		return NewValidationError("username must be 3-30 characters: letters, digits, '.', '_' or '-'")
	}
	return nil
}

// ValidatePassword enforces a basic policy: at least 8 characters, with a
// letter and a digit, and not the same as the username.
func ValidatePassword(password, username string) error {
	var v validator
	v.check(len(password) >= 8, "password must be at least 8 characters")
	v.check(len(password) <= 72, "password must be at most 72 characters (bcrypt limit)")
	var letter, digit bool
	for _, r := range password {
		if unicode.IsLetter(r) {
			letter = true
		}
		if unicode.IsDigit(r) {
			digit = true
		}
	}
	v.check(letter && digit, "password must contain at least one letter and one digit")
	v.check(!strings.EqualFold(password, username), "password must not be the same as the username")
	return v.err()
}
