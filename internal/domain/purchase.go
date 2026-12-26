package domain

import (
	"strconv"
	"strings"
	"time"

	"pharmacy-pos/internal/money"
)

// Supplier is a company the pharmacy buys stock from.
type Supplier struct {
	ID            int64
	Name          string
	ContactPerson string
	Phone         string
	Email         string
	Address       string
	Notes         string
	Active        bool
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (s *Supplier) Normalize() {
	s.Name = strings.TrimSpace(s.Name)
	s.ContactPerson = strings.TrimSpace(s.ContactPerson)
	s.Phone = strings.TrimSpace(s.Phone)
	s.Email = strings.TrimSpace(s.Email)
	s.Address = strings.TrimSpace(s.Address)
	s.Notes = strings.TrimSpace(s.Notes)
}

func (s Supplier) Validate() error {
	var v validator
	v.check(s.Name != "", "supplier name is required")
	v.check(len(s.Name) <= 120, "supplier name must be 120 characters or fewer")
	v.check(len(s.Phone) <= 40, "phone must be 40 characters or fewer")
	v.check(s.Email == "" || (strings.Contains(s.Email, "@") && len(s.Email) <= 120), "email address does not look valid")
	return v.err()
}

// PurchaseStatus tracks a purchase invoice through its life.
type PurchaseStatus string

const (
	PurchaseDraft     PurchaseStatus = "draft"     // being typed in; stock NOT yet changed
	PurchaseReceived  PurchaseStatus = "received"  // stock added; cannot be received again
	PurchaseCancelled PurchaseStatus = "cancelled" // draft discarded, or received purchase reversed
)

// PaymentStatus is the supplier-payment state of a purchase.
type PaymentStatus string

const (
	PayUnpaid  PaymentStatus = "unpaid"
	PayPartial PaymentStatus = "partial"
	PayPaid    PaymentStatus = "paid"
)

// PurchaseItem is one line on a supplier invoice. Receiving a purchase creates
// one stock batch per item.
type PurchaseItem struct {
	ID               int64
	PurchaseID       int64
	MedicineID       int64
	BatchNo          string
	ExpiryDate       time.Time
	Quantity         int64       // stock units received
	UnitCost         money.Money // cost per stock unit
	UnitPrice        money.Money // intended selling price per stock unit
	LineTotal        money.Money
	BatchID          int64 // set once received
	ReturnedQuantity int64

	MedicineName string
}

// Validate checks a purchase line. `today` is used for the expiry rule.
func (it PurchaseItem) Validate(today time.Time) error {
	var v validator
	v.check(it.MedicineID > 0, "a medicine must be selected")
	if err := ValidateNewBatch(it.BatchNo, it.ExpiryDate, it.Quantity, it.UnitCost, it.UnitPrice, today); err != nil {
		v.problems = append(v.problems, err.(*ValidationError).Problems...)
	}
	return v.err()
}

// Purchase is a supplier invoice.
type Purchase struct {
	ID              int64
	PurchaseNumber  string
	SupplierID      int64
	SupplierName    string
	InvoiceNumber   string
	PurchaseDate    time.Time
	Status          PurchaseStatus
	Subtotal        money.Money
	Discount        money.Money
	AdditionalCosts money.Money // freight, handling...
	Total           money.Money
	ReturnedAmount  money.Money // value of stock returned to the supplier
	PaymentStatus   PaymentStatus
	AmountPaid      money.Money
	Notes           string
	CreatedBy       int64
	ReceivedBy      int64
	ReceivedAt      time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	Items           []PurchaseItem
}

// Balance is what is still owed to the supplier for this invoice.
func (p Purchase) Balance() money.Money {
	b := p.Total - p.ReturnedAmount - p.AmountPaid
	if b < 0 {
		return 0
	}
	return b
}

// SupplierPayment is one movement on a supplier account. A positive Amount is
// money paid to the supplier; a negative Amount is a refund received from them.
type SupplierPayment struct {
	ID             int64
	SupplierID     int64
	SupplierName   string
	PurchaseID     int64
	PurchaseNumber string
	Amount         money.Money
	Kind           string // "payment" or "refund"
	Method         PaymentMethod
	Reference      string
	Notes          string
	CashSessionID  int64
	CreatedBy      int64
	CreatedAt      time.Time
}

// CalcTotals recomputes each line total, the subtotal and the grand total.
// It always recalculates from quantities and costs so a stale value can never
// be trusted.
func (p *Purchase) CalcTotals() error {
	var sub money.Money
	for i := range p.Items {
		lt, err := p.Items[i].UnitCost.Mul(p.Items[i].Quantity)
		if err != nil {
			return NewValidationError("a purchase line total is too large")
		}
		p.Items[i].LineTotal = lt
		if sub, err = sub.Add(lt); err != nil {
			return NewValidationError("the purchase total is too large")
		}
	}
	p.Subtotal = sub
	if p.Discount < 0 || p.AdditionalCosts < 0 {
		return NewValidationError("discount and additional costs cannot be negative")
	}
	if p.Discount > p.Subtotal {
		return NewValidationError("discount cannot be larger than the subtotal")
	}
	t, err := (p.Subtotal - p.Discount).Add(p.AdditionalCosts)
	if err != nil {
		return NewValidationError("the purchase total is too large")
	}
	p.Total = t
	return nil
}

// Validate checks the whole purchase before it is saved or received.
func (p Purchase) Validate(today time.Time) error {
	var v validator
	v.check(p.SupplierID > 0, "a supplier must be selected")
	v.check(strings.TrimSpace(p.InvoiceNumber) != "", "the supplier invoice number is required")
	v.check(len(p.InvoiceNumber) <= 60, "invoice number must be 60 characters or fewer")
	v.check(!p.PurchaseDate.IsZero(), "purchase date is required")
	v.check(len(p.Items) > 0, "add at least one item")
	for i, it := range p.Items {
		if err := it.Validate(today); err != nil {
			for _, pr := range err.(*ValidationError).Problems {
				v.problems = append(v.problems, "item "+strconv.Itoa(i+1)+": "+pr)
			}
		}
	}
	return v.err()
}
