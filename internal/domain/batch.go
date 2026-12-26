package domain

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"pharmacy-pos/internal/money"
)

// DateLayout is how dates are stored and typed (ISO format).
const DateLayout = "2006-01-02"

// BatchStatus says whether a batch may be sold.
type BatchStatus string

const (
	BatchAvailable  BatchStatus = "available"  // may be sold (if not expired)
	BatchQuarantine BatchStatus = "quarantine" // e.g. returned stock awaiting inspection
	BatchRecalled   BatchStatus = "recalled"   // never sellable
)

// Date reduces a timestamp to its calendar date (midnight, UTC) so expiry
// comparisons ignore the time of day.
func Date(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// ParseDate parses "YYYY-MM-DD".
func ParseDate(s string) (time.Time, error) {
	t, err := time.Parse(DateLayout, strings.TrimSpace(s))
	if err != nil {
		return time.Time{}, NewValidationError(fmt.Sprintf("%q is not a valid date (use YYYY-MM-DD)", s))
	}
	return t, nil
}

// Batch is one received lot of a medicine. The same medicine can have many
// batches with different expiry dates, costs and prices.
type Batch struct {
	ID             int64
	MedicineID     int64
	BatchNo        string
	ExpiryDate     time.Time
	UnitCost       money.Money // purchase cost per stock unit
	UnitPrice      money.Money // selling price per stock unit
	Quantity       int64       // units on hand
	Status         BatchStatus
	SupplierID     int64 // 0 when unknown
	PurchaseID     int64 // 0 when not from a purchase
	SourceReturnID int64 // set for batches created from a customer return
	Notes          string
	CreatedAt      time.Time
	UpdatedAt      time.Time

	// Filled by queries that join the medicine table.
	MedicineName string
}

// IsExpired reports whether the batch is past its expiry date. A batch is
// still sellable on its expiry date itself.
func (b Batch) IsExpired(today time.Time) bool { return b.ExpiryDate.Before(Date(today)) }

// IsSellable is the single place that decides whether a batch may be sold.
func (b Batch) IsSellable(today time.Time) bool {
	return b.Status == BatchAvailable && !b.IsExpired(today) && b.Quantity > 0
}

// NearExpiry reports whether the batch expires within the next `days` days.
func (b Batch) NearExpiry(today time.Time, days int) bool {
	t := Date(today)
	return !b.IsExpired(today) && !b.ExpiryDate.After(t.AddDate(0, 0, days))
}

// ValidateNewBatch checks the fields entered when receiving stock.
func ValidateNewBatch(batchNo string, expiry time.Time, qty int64, cost, price money.Money, today time.Time) error {
	var v validator
	v.check(strings.TrimSpace(batchNo) != "", "batch number is required")
	v.check(len(batchNo) <= 50, "batch number must be 50 characters or fewer")
	v.check(!expiry.IsZero(), "expiry date is required")
	if !expiry.IsZero() {
		v.check(!expiry.Before(Date(today)), "expiry date is in the past; expired stock cannot be received")
		v.check(expiry.Before(Date(today).AddDate(20, 0, 0)), "expiry date is more than 20 years away; please check it")
	}
	v.check(qty > 0, "quantity must be greater than zero")
	v.check(qty <= 10_000_000, "quantity is unreasonably large")
	v.check(cost >= 0, "cost cannot be negative")
	v.check(price >= 0, "selling price cannot be negative")
	return v.err()
}

// Allocation says "take Quantity units from this batch at this price".
type Allocation struct {
	BatchID   int64
	BatchNo   string
	Expiry    time.Time
	Quantity  int64
	UnitPrice money.Money
	UnitCost  money.Money
}

// AllocateFEFO chooses stock for `qty` units using First Expired, First Out:
// batches that expire soonest are used first. Expired, recalled, quarantined
// and empty batches are skipped. It never mutates its input.
//
// It returns ErrInsufficientStock (wrapped with the available amount) when the
// sellable stock cannot cover the request.
func AllocateFEFO(batches []Batch, qty int64, today time.Time) ([]Allocation, error) {
	if qty <= 0 {
		return nil, NewValidationError("quantity must be greater than zero")
	}
	eligible := make([]Batch, 0, len(batches))
	var available int64
	for _, b := range batches {
		if b.IsSellable(today) {
			eligible = append(eligible, b)
			available += b.Quantity
		}
	}
	if available < qty {
		return nil, fmt.Errorf("%w: requested %d but only %d sellable", ErrInsufficientStock, qty, available)
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		if !eligible[i].ExpiryDate.Equal(eligible[j].ExpiryDate) {
			return eligible[i].ExpiryDate.Before(eligible[j].ExpiryDate)
		}
		return eligible[i].ID < eligible[j].ID
	})
	var out []Allocation
	remaining := qty
	for _, b := range eligible {
		if remaining == 0 {
			break
		}
		take := b.Quantity
		if take > remaining {
			take = remaining
		}
		out = append(out, Allocation{
			BatchID: b.ID, BatchNo: b.BatchNo, Expiry: b.ExpiryDate,
			Quantity: take, UnitPrice: b.UnitPrice, UnitCost: b.UnitCost,
		})
		remaining -= take
	}
	return out, nil
}
