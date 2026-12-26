package domain

import (
	"errors"
	"testing"
	"time"

	"pharmacy-pos/internal/money"
)

var today = time.Date(2026, 10, 22, 15, 30, 0, 0, time.UTC)

func d(s string) time.Time {
	t, err := ParseDate(s)
	if err != nil {
		panic(err)
	}
	return t
}

func validMedicine() Medicine {
	return Medicine{Name: "Panadol", DosageForm: "Tablet", StockUnit: "tablet", UnitsPerPack: 10, PackName: "strip", ReorderThreshold: 20}
}

func TestMedicineValidation(t *testing.T) {
	m := validMedicine()
	m.Normalize()
	if err := m.Validate(); err != nil {
		t.Fatalf("valid medicine rejected: %v", err)
	}

	empty := Medicine{}
	empty.Normalize()
	err := empty.Validate()
	if !errors.Is(err, ErrValidation) {
		t.Fatalf("empty medicine should fail validation, got %v", err)
	}

	blankName := validMedicine()
	blankName.Name = "   "
	blankName.Normalize()
	if err := blankName.Validate(); err == nil {
		t.Fatal("whitespace-only name must be rejected")
	}

	noPackName := validMedicine()
	noPackName.PackName = ""
	if err := noPackName.Validate(); err == nil {
		t.Fatal("units per pack > 1 without a pack name must be rejected")
	}

	badBarcode := validMedicine()
	badBarcode.Barcode = "12 34"
	if err := badBarcode.Validate(); err == nil {
		t.Fatal("barcode containing a space must be rejected")
	}

	negative := validMedicine()
	negative.ReorderThreshold = -1
	if err := negative.Validate(); err == nil {
		t.Fatal("negative reorder threshold must be rejected")
	}
}

func TestBatchExpiryRules(t *testing.T) {
	onDay := Batch{ExpiryDate: d("2026-10-22"), Status: BatchAvailable, Quantity: 5}
	if onDay.IsExpired(today) || !onDay.IsSellable(today) {
		t.Error("a batch is still sellable on its expiry date")
	}
	yesterday := Batch{ExpiryDate: d("2026-10-21"), Status: BatchAvailable, Quantity: 5}
	if !yesterday.IsExpired(today) || yesterday.IsSellable(today) {
		t.Error("a batch past its expiry date must not be sellable")
	}
	recalled := Batch{ExpiryDate: d("2030-01-01"), Status: BatchRecalled, Quantity: 5}
	quarantined := Batch{ExpiryDate: d("2030-01-01"), Status: BatchQuarantine, Quantity: 5}
	if recalled.IsSellable(today) || quarantined.IsSellable(today) {
		t.Error("recalled and quarantined batches must not be sellable")
	}
	empty := Batch{ExpiryDate: d("2030-01-01"), Status: BatchAvailable, Quantity: 0}
	if empty.IsSellable(today) {
		t.Error("an empty batch is not sellable")
	}
	if !(Batch{ExpiryDate: d("2026-12-01")}).NearExpiry(today, 90) {
		t.Error("batch expiring in ~40 days is near expiry for a 90 day window")
	}
	if (Batch{ExpiryDate: d("2027-12-01")}).NearExpiry(today, 90) {
		t.Error("batch expiring in over a year is not near expiry")
	}
}

func TestValidateNewBatch(t *testing.T) {
	ok := func() error { return ValidateNewBatch("B1", d("2027-01-01"), 10, 100, 150, today) }
	if err := ok(); err != nil {
		t.Fatalf("valid batch rejected: %v", err)
	}
	cases := map[string]error{
		"no batch number": ValidateNewBatch("", d("2027-01-01"), 10, 100, 150, today),
		"expired":         ValidateNewBatch("B1", d("2026-01-01"), 10, 100, 150, today),
		"zero quantity":   ValidateNewBatch("B1", d("2027-01-01"), 0, 100, 150, today),
		"negative cost":   ValidateNewBatch("B1", d("2027-01-01"), 1, -1, 150, today),
		"no expiry":       ValidateNewBatch("B1", time.Time{}, 1, 100, 150, today),
	}
	for name, err := range cases {
		if !errors.Is(err, ErrValidation) {
			t.Errorf("%s: expected validation error, got %v", name, err)
		}
	}
	if _, err := ParseDate("2026-13-45"); err == nil {
		t.Error("invalid calendar date must be rejected")
	}
}

func TestAllocateFEFO(t *testing.T) {
	batches := []Batch{
		{ID: 1, BatchNo: "LATE", ExpiryDate: d("2028-01-01"), Quantity: 50, Status: BatchAvailable, UnitPrice: 200},
		{ID: 2, BatchNo: "SOON", ExpiryDate: d("2027-01-01"), Quantity: 10, Status: BatchAvailable, UnitPrice: 180},
		{ID: 3, BatchNo: "EXPIRED", ExpiryDate: d("2026-01-01"), Quantity: 100, Status: BatchAvailable, UnitPrice: 150},
		{ID: 4, BatchNo: "RECALL", ExpiryDate: d("2026-11-01"), Quantity: 100, Status: BatchRecalled, UnitPrice: 150},
		{ID: 5, BatchNo: "QUAR", ExpiryDate: d("2026-11-01"), Quantity: 100, Status: BatchQuarantine, UnitPrice: 150},
	}
	got, err := AllocateFEFO(batches, 25, today)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].BatchID != 2 || got[0].Quantity != 10 || got[1].BatchID != 1 || got[1].Quantity != 15 {
		t.Fatalf("FEFO must take 10 from the soonest batch then 15 from the next: %+v", got)
	}
	if got[0].UnitPrice != 180 || got[1].UnitPrice != 200 {
		t.Fatalf("each allocation keeps its own batch price: %+v", got)
	}
	if batches[1].Quantity != 10 {
		t.Fatal("AllocateFEFO must not modify its input")
	}

	// 60 units are sellable (10 + 50). Expired, recalled and quarantined stock does not count.
	if _, err := AllocateFEFO(batches, 61, today); !errors.Is(err, ErrInsufficientStock) {
		t.Fatalf("expected ErrInsufficientStock, got %v", err)
	}
	if _, err := AllocateFEFO(batches, 60, today); err != nil {
		t.Fatalf("exactly the sellable amount must succeed: %v", err)
	}
	if _, err := AllocateFEFO(batches, 0, today); err == nil {
		t.Fatal("zero quantity must be rejected")
	}
	if _, err := AllocateFEFO(batches, -3, today); err == nil {
		t.Fatal("negative quantity must be rejected")
	}
}

func TestAllocateFEFOTieBreaksByID(t *testing.T) {
	batches := []Batch{
		{ID: 9, ExpiryDate: d("2027-01-01"), Quantity: 5, Status: BatchAvailable},
		{ID: 3, ExpiryDate: d("2027-01-01"), Quantity: 5, Status: BatchAvailable},
	}
	got, _ := AllocateFEFO(batches, 5, today)
	if got[0].BatchID != 3 {
		t.Fatalf("same expiry: oldest batch (lowest id) goes first, got %d", got[0].BatchID)
	}
}

func TestCalcTotals(t *testing.T) {
	// subtotal Rs 1000.00, discount Rs 100.00, tax 17% of 900.00 = 153.00
	tot, err := CalcTotals(100000, 10000, 1700)
	if err != nil {
		t.Fatal(err)
	}
	if tot.Tax != 15300 || tot.Total != 105300 {
		t.Fatalf("got %+v", tot)
	}
	if _, err := CalcTotals(1000, 2000, 0); err == nil {
		t.Fatal("discount above subtotal must be rejected")
	}
	if _, err := CalcTotals(-1, 0, 0); err == nil {
		t.Fatal("negative subtotal must be rejected")
	}
	if _, err := CalcTotals(1000, 0, 20000); err == nil {
		t.Fatal("tax above 100% must be rejected")
	}
	if DiscountFromPercent(100000, 500) != 5000 {
		t.Fatal("5% of Rs 1000 is Rs 50")
	}
}

func TestCalcChange(t *testing.T) {
	if c, err := CalcChange(PayCash, 10050, 20000); err != nil || c != 9950 {
		t.Fatalf("change = %v, %v", c, err)
	}
	if _, err := CalcChange(PayCash, 10050, 10000); err == nil {
		t.Fatal("cash below total must be rejected")
	}
	if _, err := CalcChange(PayCard, 10050, 20000); err == nil {
		t.Fatal("card payment must equal the total")
	}
	if c, err := CalcChange(PayCard, 10050, 10050); err != nil || c != 0 {
		t.Fatalf("exact card payment: %v, %v", c, err)
	}
	if _, err := CalcChange("bitcoin", 100, 100); err == nil {
		t.Fatal("unknown payment method must be rejected")
	}
	if _, err := CalcChange(PayCash, 100, -5); err == nil {
		t.Fatal("negative tender must be rejected")
	}
}

// Refunds must never create or destroy money: the sum of partial refunds is
// exactly the sale total once everything has come back.
func TestRefundForNeverExceedsTotal(t *testing.T) {
	var subtotal money.Money = 10000 // 3 units at 33.33 = 99.99 would be unusual; use 10000 over 3 lines
	var total money.Money = 9333     // after a discount
	r1 := RefundFor(3333, subtotal, total, 0, false)
	r2 := RefundFor(6666, subtotal, total, r1, false)
	r3 := RefundFor(subtotal, subtotal, total, r1+r2, true)
	if r1+r2+r3 != total {
		t.Fatalf("refunds %d+%d+%d = %d, want exactly %d", r1, r2, r3, r1+r2+r3, total)
	}
	if got := RefundFor(5000, subtotal, total, total, false); got != 0 {
		t.Fatalf("nothing left to refund, got %d", got)
	}
}

func TestPurchaseTotals(t *testing.T) {
	p := Purchase{
		Items: []PurchaseItem{
			{Quantity: 10, UnitCost: 1050},
			{Quantity: 3, UnitCost: 20000},
		},
		Discount:        5000,
		AdditionalCosts: 2500,
	}
	if err := p.CalcTotals(); err != nil {
		t.Fatal(err)
	}
	// 10*10.50 = 105.00 ; 3*200 = 600.00 ; subtotal 705.00 ; -50.00 +25.00 = 680.00
	if p.Subtotal != 70500 || p.Total != 68000 || p.Items[0].LineTotal != 10500 {
		t.Fatalf("got subtotal=%d total=%d line0=%d", p.Subtotal, p.Total, p.Items[0].LineTotal)
	}
	p.Discount = 999999
	if err := p.CalcTotals(); err == nil {
		t.Fatal("a discount above the subtotal must be rejected")
	}
}

func TestPurchaseValidation(t *testing.T) {
	p := Purchase{SupplierID: 1, InvoiceNumber: "INV-1", PurchaseDate: today,
		Items: []PurchaseItem{{MedicineID: 1, BatchNo: "B1", ExpiryDate: d("2027-06-01"), Quantity: 5, UnitCost: 100, UnitPrice: 150}}}
	if err := p.Validate(today); err != nil {
		t.Fatalf("valid purchase rejected: %v", err)
	}
	p.Items[0].ExpiryDate = d("2025-01-01")
	if err := p.Validate(today); !errors.Is(err, ErrValidation) {
		t.Fatalf("expired item must be rejected: %v", err)
	}
	if err := (Purchase{SupplierID: 1, InvoiceNumber: "X", PurchaseDate: today}).Validate(today); err == nil {
		t.Fatal("a purchase with no items must be rejected")
	}
}

func TestRolePermissions(t *testing.T) {
	if !RoleAdmin.Can(PermUsersManage) || !RoleAdmin.Can(PermBackupManage) {
		t.Error("admin can manage users and backups")
	}
	for _, p := range []Permission{PermUsersManage, PermMedicinesManage, PermPurchasesManage, PermReturnsProcess,
		PermSettingsManage, PermBackupManage, PermReportsView, PermInventoryManage, PermSalesViewAll, PermCustomersManage} {
		if RoleCashier.Can(p) {
			t.Errorf("cashier must not have %s", p)
		}
	}
	if !RoleCashier.Can(PermSalesCreate) || !RoleCashier.Can(PermMedicinesView) || !RoleCashier.Can(PermCustomerPayments) {
		t.Error("cashier can sell, view medicines, and record customer payments")
	}
	if !RolePharmacist.Can(PermMedicinesManage) || !RolePharmacist.Can(PermCustomerPayments) {
		t.Error("pharmacist can manage medicines and record customer payments")
	}
	if Role("hacker").Can(PermSalesCreate) || Role("hacker").Valid() {
		t.Error("unknown roles have no permissions")
	}
}

func TestPasswordAndUsernamePolicy(t *testing.T) {
	if ValidatePassword("Sup3rSecret", "admin") != nil {
		t.Error("good password rejected")
	}
	for _, bad := range []string{"short1", "alllettersnodigit", "12345678", "admin123"} {
		if bad == "admin123" {
			if ValidatePassword(bad, "admin123") == nil {
				t.Error("password equal to username must be rejected")
			}
			continue
		}
		if ValidatePassword(bad, "admin") == nil {
			t.Errorf("password %q should be rejected", bad)
		}
	}
	if ValidateUsername("ab") == nil || ValidateUsername("has space") == nil || ValidateUsername("good.name") != nil {
		t.Error("username policy wrong")
	}
}

func TestSettingsValidation(t *testing.T) {
	s := DefaultSettings()
	if err := s.Validate(); err != nil {
		t.Fatalf("defaults must be valid: %v", err)
	}
	if s.EffectiveTaxBP() != 0 {
		t.Error("tax is off by default")
	}
	s.TaxEnabled, s.TaxRateBP = true, 1700
	if s.EffectiveTaxBP() != 1700 {
		t.Error("tax rate applies when enabled")
	}
	bad := DefaultSettings()
	bad.NearExpiryDays = 0
	if bad.Validate() == nil {
		t.Error("near-expiry period of 0 must be rejected")
	}
	bad = DefaultSettings()
	bad.CashierMaxDiscountBP = 20000
	if bad.Validate() == nil {
		t.Error("discount limit above 100% must be rejected")
	}
	if !s.AutoBackupEnabled || s.AutoBackupKeep < 1 {
		t.Error("automatic backups must be enabled with a positive retention count by default")
	}
	for _, keep := range []int{0, -1, 366} {
		bad = DefaultSettings()
		bad.AutoBackupKeep = keep
		if bad.Validate() == nil {
			t.Errorf("automatic backup retention %d must be rejected", keep)
		}
	}
}

func TestSupplierValidation(t *testing.T) {
	if (Supplier{Name: "ACME", Email: "a@b.com"}).Validate() != nil {
		t.Error("valid supplier rejected")
	}
	if (Supplier{}).Validate() == nil || (Supplier{Name: "X", Email: "nope"}).Validate() == nil {
		t.Error("invalid supplier accepted")
	}
}
