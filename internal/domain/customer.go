package domain

import (
	"strings"
	"time"

	"pharmacy-pos/internal/money"
)

// Customer is a person or business that can buy on credit. A credit limit of
// zero means "cash only": the customer may still be selected so the sale is
// linked to them, but no unpaid balance is allowed.
type Customer struct {
	ID          int64
	Name        string
	Phone       string
	Address     string
	Notes       string
	CreditLimit money.Money
	Active      bool
	CreatedAt   time.Time
	UpdatedAt   time.Time

	// Computed by list/statement queries.
	Outstanding   money.Money
	LastSaleAt    time.Time
	SalesCount    int64
	LastPaymentAt time.Time
}

func (c *Customer) Normalize() {
	c.Name = strings.TrimSpace(c.Name)
	c.Phone = strings.TrimSpace(c.Phone)
	c.Address = strings.TrimSpace(c.Address)
	c.Notes = strings.TrimSpace(c.Notes)
}

func (c Customer) Validate() error {
	var v validator
	v.check(c.Name != "", "customer name is required")
	v.check(len(c.Name) <= 120, "customer name must be 120 characters or fewer")
	v.check(len(c.Phone) <= 40, "phone must be 40 characters or fewer")
	v.check(len(c.Address) <= 250, "address must be 250 characters or fewer")
	v.check(len(c.Notes) <= 500, "notes must be 500 characters or fewer")
	v.check(c.CreditLimit >= 0, "credit limit cannot be negative")
	v.check(c.CreditLimit <= money.Max, "credit limit is too large")
	return v.err()
}

// AvailableCredit is how much more may be charged to the account. A zero
// credit limit always returns zero, even if the customer somehow has no debt.
func (c Customer) AvailableCredit() money.Money {
	if c.CreditLimit <= 0 || c.Outstanding >= c.CreditLimit {
		return 0
	}
	return c.CreditLimit - c.Outstanding
}

// Expense is money spent by the pharmacy (rent, salaries, utilities...).
type Expense struct {
	ID            int64
	Category      string
	Description   string
	Amount        money.Money
	ExpenseDate   time.Time
	PaymentMethod PaymentMethod
	Reference     string
	CashSessionID int64
	CreatedBy     int64
	CreatedByName string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (e *Expense) Normalize() {
	e.Category = strings.TrimSpace(e.Category)
	e.Description = strings.TrimSpace(e.Description)
	e.Reference = strings.TrimSpace(e.Reference)
}

func (e Expense) Validate() error {
	var v validator
	v.check(e.Category != "", "expense category is required")
	v.check(len(e.Category) <= 60, "category must be 60 characters or fewer")
	v.check(len(e.Description) <= 250, "description must be 250 characters or fewer")
	v.check(e.Amount > 0, "expense amount must be greater than zero")
	v.check(e.Amount <= money.Max, "expense amount is too large")
	v.check(!e.ExpenseDate.IsZero(), "expense date is required")
	v.check(e.PaymentMethod.Valid(), "choose a valid payment method")
	v.check(len(e.Reference) <= 80, "reference must be 80 characters or fewer")
	return v.err()
}

// HeldCartLine is one medicine and quantity in a parked cart.
type HeldCartLine struct {
	MedicineID int64 `json:"medicine_id"`
	Quantity   int64 `json:"quantity"`
}

// HeldSale is a cart parked at the till so the cashier can serve someone else.
type HeldSale struct {
	ID           int64
	HoldNumber   string
	CashierID    int64
	CashierName  string
	CustomerID   int64
	CustomerName string
	Cart         []HeldCartLine
	CartJSON     string
	Discount     money.Money
	Notes        string
	CreatedAt    time.Time
}

// PurchaseReturnItem is one batch line sent back to a supplier.
type PurchaseReturnItem struct {
	ID               int64
	PurchaseReturnID int64
	PurchaseItemID   int64
	MedicineID       int64
	MedicineName     string
	BatchID          int64
	BatchNo          string
	Quantity         int64
	UnitCost         money.Money
	LineTotal        money.Money
}

// PurchaseReturn is a supplier credit note for stock returned to a supplier.
type PurchaseReturn struct {
	ID             int64
	ReturnNumber   string
	PurchaseID     int64
	PurchaseNumber string
	SupplierID     int64
	SupplierName   string
	Reason         string
	RefundAmount   money.Money
	RefundMethod   string
	Reference      string
	CreatedBy      int64
	CreatedByName  string
	CreatedAt      time.Time
	Items          []PurchaseReturnItem
}

// PurchaseReturnLine is one requested line in a supplier return.
type PurchaseReturnLine struct {
	PurchaseItemID int64
	Quantity       int64
}

// CashSession is one cash drawer shift.
type CashSession struct {
	ID              int64
	OpenedAt        time.Time
	OpeningCash     money.Money
	OpenedBy        int64
	OpenedByName    string
	ClosedAt        time.Time
	ClosingCash     money.Money
	ExpectedCash    money.Money
	Difference      money.Money
	Notes           string
	ClosedBy        int64
	ClosedByName    string
	TracksSessionID bool
}

// CashSummary explains how the expected drawer amount was calculated.
type CashSummary struct {
	OpeningCash          money.Money
	CashSales            money.Money
	CashRefunds          money.Money
	CustomerCashPayments money.Money
	SupplierCashPayments money.Money
	SupplierCashRefunds  money.Money
	CashExpenses         money.Money
	Adjustments          money.Money
	ExpectedCash         money.Money
}

// CashAdjustment is a paid-in or paid-out correction to the drawer.
type CashAdjustment struct {
	ID        int64
	SessionID int64
	Amount    money.Money // positive = paid in, negative = paid out
	Reason    string
	CreatedBy int64
	CreatedAt time.Time
}

// CustomerPayment is money received against a customer's account.
type CustomerPayment struct {
	ID            int64
	CustomerID    int64
	Amount        money.Money
	Method        PaymentMethod
	Reference     string
	Notes         string
	CashSessionID int64
	CreatedBy     int64
	CreatedAt     time.Time
}

// CustomerStatement is a customer's credit history: sales with a balance and
// the payments received.
type CustomerStatement struct {
	Customer Customer
	Sales    []Sale
	Payments []CustomerPayment
}
