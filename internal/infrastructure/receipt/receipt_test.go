package receipt

import (
	"strings"
	"testing"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

func TestRenderShowsMixedPriceBreakdown(t *testing.T) {
	s := domain.DefaultSettings()
	sale := domain.Sale{
		ReceiptNumber: "RCT-000001",
		CreatedAt:     time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		CashierName:   "cashier1",
		Status:        domain.SaleCompleted,
		Subtotal:      money.Money(5600),
		Total:         money.Money(5600),
		Items: []domain.SaleItem{
			{MedicineID: 1, MedicineName: "Paracetamol", Quantity: 2, UnitPrice: money.Money(1000), LineTotal: money.Money(2000)},
			{MedicineID: 1, MedicineName: "Paracetamol", Quantity: 3, UnitPrice: money.Money(1200), LineTotal: money.Money(3600)},
		},
		Payments: []domain.Payment{{Method: domain.PayCash, Amount: money.Money(5600), Tendered: money.Money(6000), Change: money.Money(400)}},
	}
	out := Render(s, sale, time.UTC)
	if strings.Contains(out, "mixed prices") {
		t.Fatalf("receipt should show per-price tiers instead of 'mixed prices':\n%s", out)
	}
	for _, want := range []string{"2 x 10.00", "20.00", "3 x 12.00", "36.00", "56.00"} {
		if !strings.Contains(out, want) {
			t.Errorf("receipt missing %q:\n%s", want, out)
		}
	}
}
