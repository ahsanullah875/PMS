package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

func TestSalesHistoryFiltersAndCancelConfirmation(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token
	must(t, g.app.SeedDemoData(g.ctx, tok))
	medicines, err := g.app.ListMedicines(g.ctx, tok, "", false)
	must(t, err)
	if len(medicines) == 0 {
		t.Fatal("demo data should provide a medicine for the sales history test")
	}
	_, err = g.app.CompleteSale(g.ctx, tok, application.CompleteSaleRequest{
		SubmissionID: "sales-history-ui-test",
		Lines:        []application.CartLine{{MedicineID: medicines[0].ID, Quantity: 1}},
		Method:       domain.PayCash,
		Tendered:     100000000,
	})
	must(t, err)

	g.ui.navigate("sales")
	root := g.content()
	for _, label := range []string{"Sales History", "Receipt number", "From", "To", "Status", "Payment"} {
		if !hasText(root, label) {
			t.Errorf("Sales History screen is missing %q", label)
		}
	}
	if findButton(root, "Today") == nil || findButton(root, "New Sale") == nil {
		t.Fatal("Sales History quick-date and new-sale actions should be available")
	}

	var table *dataTable
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 11 && candidate.cols[0] == "Receipt" {
			table = candidate
		}
	})
	if table == nil || len(table.rows) != 1 {
		t.Fatalf("expected one sale row, got table %v", table)
	}
	table.Select(widget.TableCellID{Row: 0, Col: 0})
	cancel := findButton(root, "Cancel whole sale")
	if cancel == nil || cancel.Disabled() {
		t.Fatal("a selected completed sale should enable cancellation")
	}
	test.Tap(cancel)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || findButton(confirmation, "Cancel sale") == nil {
		t.Fatal("whole-sale confirmation should name the cancel action")
	}
	test.Tap(findButton(confirmation, "Cancel"))
	sales, err := g.app.ListSales(g.ctx, tok, repository.SaleFilter{})
	must(t, err)
	if len(sales) != 1 || sales[0].Status != domain.SaleCompleted {
		t.Fatal("cancelling the confirmation should leave the sale unchanged")
	}
}

func TestSaleStatusBadgesUseWords(t *testing.T) {
	for _, tc := range []struct {
		status domain.SaleStatus
		want   string
	}{
		{domain.SaleCompleted, "Completed"},
		{domain.SaleReturned, "Returned"},
		{domain.SalePartiallyReturned, "Partially returned"},
		{domain.SaleCancelled, "Cancelled"},
	} {
		got, _, _ := saleStatusBadge(tc.status)
		if got != tc.want {
			t.Errorf("saleStatusBadge(%q) = %q, want %q", tc.status, got, tc.want)
		}
	}
}
