package domain

import (
	"fmt"
	"time"

	"pharmacy-pos/internal/money"
)

// PaymentMethod records how a customer paid. Only "cash" is handled
// physically by the app; card/wallet entries are labels for what happened on
// an external terminal. No payment is ever processed online.
type PaymentMethod string

const (
	PayCash         PaymentMethod = "cash"
	PayCard         PaymentMethod = "card"
	PayMobileWallet PaymentMethod = "mobile_wallet"
	PayOther        PaymentMethod = "other"
)

var PaymentMethods = []PaymentMethod{PayCash, PayCard, PayMobileWallet, PayOther}

func (m PaymentMethod) Valid() bool {
	for _, x := range PaymentMethods {
		if x == m {
			return true
		}
	}
	return false
}

// SaleStatus describes where a sale stands after any returns.
type SaleStatus string

const (
	SaleCompleted         SaleStatus = "completed"
	SalePartiallyReturned SaleStatus = "partially_returned"
	SaleReturned          SaleStatus = "returned"  // everything returned through the returns workflow
	SaleCancelled         SaleStatus = "cancelled" // whole sale cancelled
)

// SaleItem is one batch allocation of a sale. A cart line of 30 units that
// spans two batches becomes two SaleItems, so every unit sold can be traced to
// its batch, cost and price.
type SaleItem struct {
	ID               int64
	SaleID           int64
	MedicineID       int64
	BatchID          int64
	Quantity         int64
	UnitPrice        money.Money
	UnitCost         money.Money
	LineTotal        money.Money
	ReturnedQuantity int64

	MedicineName string
	BatchNo      string
	ExpiryDate   time.Time
}

// ReturnableQuantity is how many units of this line can still be returned.
func (si SaleItem) ReturnableQuantity() int64 { return si.Quantity - si.ReturnedQuantity }

// Payment is the settlement of a sale. A sale may have more than one payment
// row (for example part cash and part card); Payment is the first/primary row
// kept for compatibility with callers that only need one method.
type Payment struct {
	ID            int64
	SaleID        int64
	Method        PaymentMethod
	Amount        money.Money // the portion that settles the sale
	Tendered      money.Money // what the customer handed over (cash may exceed Amount)
	Change        money.Money
	Reference     string
	Notes         string
	CashSessionID int64
	CreatedAt     time.Time
}

// SalePaymentStatus says how much of a sale has been settled.
type SalePaymentStatus string

const (
	SalePaid     SalePaymentStatus = "paid"
	SalePartial  SalePaymentStatus = "partial"
	SaleDue      SalePaymentStatus = "due"
	SaleRefunded SalePaymentStatus = "refunded"
)

// Sale is a completed customer transaction.
type Sale struct {
	ID            int64
	ReceiptNumber string
	SubmissionID  string // unique per checkout attempt; makes double-clicks harmless
	CashierID     int64
	CashierName   string
	CustomerID    int64
	CustomerName  string
	Status        SaleStatus
	Subtotal      money.Money
	Discount      money.Money
	Tax           money.Money
	Total         money.Money
	AmountPaid    money.Money
	DueAmount     money.Money
	PaymentStatus SalePaymentStatus
	Notes         string
	CreatedAt     time.Time
	Items         []SaleItem
	Payment       Payment   // first payment, kept for compatibility
	Payments      []Payment // all payments in the order they were recorded
}

// Totals is the result of pricing a cart.
type Totals struct {
	Subtotal money.Money
	Discount money.Money
	Tax      money.Money
	Total    money.Money
}

// CalcTotals prices a sale: total = subtotal - discount + tax, where tax is
// charged on the discounted amount at taxBP basis points (100 bp = 1%).
func CalcTotals(subtotal, discount money.Money, taxBP int64) (Totals, error) {
	if subtotal < 0 || discount < 0 {
		return Totals{}, NewValidationError("amounts cannot be negative")
	}
	if discount > subtotal {
		return Totals{}, NewValidationError("discount cannot be larger than the subtotal")
	}
	if taxBP < 0 || taxBP > 10000 {
		return Totals{}, NewValidationError("tax rate must be between 0% and 100%")
	}
	net := subtotal - discount
	tax := net.BasisPoints(taxBP)
	total, err := net.Add(tax)
	if err != nil {
		return Totals{}, NewValidationError("the total is too large")
	}
	return Totals{Subtotal: subtotal, Discount: discount, Tax: tax, Total: total}, nil
}

// DiscountFromPercent converts a percentage in basis points of the subtotal
// into an amount (rounded half up).
func DiscountFromPercent(subtotal money.Money, bp int64) money.Money {
	return subtotal.BasisPoints(bp)
}

// CalcChange validates a payment against the total and returns the change.
// Cash must cover the total; other methods must equal it exactly (the app
// records a payment type, it does not process partial card payments).
func CalcChange(method PaymentMethod, total, tendered money.Money) (money.Money, error) {
	if !method.Valid() {
		return 0, NewValidationError("choose a valid payment method")
	}
	if tendered < 0 {
		return 0, NewValidationError("payment amount cannot be negative")
	}
	if method == PayCash {
		if tendered < total {
			return 0, NewValidationError(fmt.Sprintf("cash received (%s) is less than the total (%s)", tendered, total))
		}
		return tendered - total, nil
	}
	if tendered != total {
		return 0, NewValidationError("for non-cash payments the amount must equal the total")
	}
	return 0, nil
}

// Return records items taken back from a sale (or a whole cancellation).
type Return struct {
	ID              int64
	ReturnNumber    string
	SaleID          int64
	ReceiptNumber   string
	Kind            string // "return" or "cancellation"
	Reason          string
	RefundMethod    PaymentMethod
	RefundAmount    money.Money
	RefundNetAmount money.Money // refund excluding tax, for profit reports
	CreditApplied   money.Money // part of the refund that reduced customer debt
	CashRefund      money.Money // part actually paid back in cash/card/etc.
	CashSessionID   int64
	CreatedBy       int64
	CreatedAt       time.Time
	Items           []ReturnItem
}

// ReturnItem is a quantity returned from one sale line.
type ReturnItem struct {
	ID                int64
	ReturnID          int64
	SaleItemID        int64
	Quantity          int64
	QuarantineBatchID int64
}

// RefundFor works out how much money goes back to the customer.
//
// Discounts and tax were applied to the whole sale, so a refund is the share
// of the sale total that the returned goods represent. To make sure we never
// refund more than was paid, or leave a stray paisa behind, we compute the
// CUMULATIVE refund due for everything returned so far (rounded down) and then
// subtract what was already refunded. When every unit has come back the refund
// is exactly the sale total.
//
//	cumulativeGross  value (at sold prices) of all units returned so far, including this return
//	soldGross        subtotal of the sale
//	allReturned      true when this return brings back every unit sold
func RefundFor(cumulativeGross, soldGross, saleTotal, alreadyRefunded money.Money, allReturned bool) money.Money {
	var due money.Money
	if allReturned {
		due = saleTotal
	} else {
		due = saleTotal.ProRate(int64(cumulativeGross), int64(soldGross))
	}
	if due <= alreadyRefunded {
		return 0
	}
	return due - alreadyRefunded
}
