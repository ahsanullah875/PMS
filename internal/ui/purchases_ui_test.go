package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
)

func TestPurchasesStatusActionsAndReceiveConfirmation(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token
	supplier, err := g.app.CreateSupplier(g.ctx, tok, domain.Supplier{Name: "Purchase Supplier"})
	must(t, err)
	medicine, err := g.app.CreateMedicine(g.ctx, tok, domain.Medicine{
		Name: "Purchase Medicine", DosageForm: "Tablet", StockUnit: "tablet", Barcode: "9012345678901",
	})
	must(t, err)
	purchase, err := g.app.SaveDraftPurchase(g.ctx, tok, domain.Purchase{
		SupplierID: supplier.ID, InvoiceNumber: "INV-UI-1", PurchaseDate: g.app.Today(),
		Items: []domain.PurchaseItem{{
			MedicineID: medicine.ID, BatchNo: "B-UI-1", ExpiryDate: g.app.Today().AddDate(1, 0, 0),
			Quantity: 10, UnitCost: 100, UnitPrice: 250,
		}},
	})
	must(t, err)

	test.Tap(g.ui.navBtns["purchases"])
	root := g.content()
	if g.ui.current != "purchases" {
		t.Fatalf("current screen = %q, want purchases", g.ui.current)
	}
	for _, label := range []string{"Purchases", "New purchase", "Saving a purchase only records the invoice"} {
		if !hasText(root, label) && findButton(root, label) == nil {
			t.Errorf("Purchases screen is missing %q", label)
		}
	}
	var table *dataTable
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 10 {
			table = candidate
		}
	})
	if table == nil || len(table.rows) != 1 {
		t.Fatalf("expected one purchase row, table=%v", table)
	}
	row := table.rows[0]
	if row[4] != "Draft" || row[9] != "Unpaid" || row[5] != g.ui.fmtMoney(purchase.Total) {
		t.Fatalf("purchase display row = %v", row)
	}
	status := findStyledCell(root, 0, 4)
	if status == nil || status.style.text != "Draft" {
		t.Errorf("draft status label = %+v", status)
	}

	for _, label := range []string{"Open / edit", "Receive stock", "Record supplier payment", "Return to supplier...", "Cancel purchase"} {
		button := findButton(root, label)
		if button == nil || !button.Disabled() {
			t.Errorf("%q should be disabled before selection", label)
		}
	}
	table.Select(widget.TableCellID{Row: 0, Col: 0})
	receive := findButton(root, "Receive stock")
	if receive == nil || receive.Disabled() {
		t.Fatal("Receive stock should be enabled for a selected draft")
	}
	if button := findButton(root, "Record supplier payment"); button == nil || !button.Disabled() {
		t.Fatal("supplier payment should be disabled until stock is received")
	}
	test.Tap(receive)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || findButton(confirmation, "Receive stock") == nil {
		t.Fatal("receiving stock should ask for confirmation with an explicit action label")
	}
	test.Tap(findButton(confirmation, "Cancel"))
	refreshed, err := g.app.GetPurchase(g.ctx, tok, purchase.ID)
	must(t, err)
	if refreshed.Status != domain.PurchaseDraft {
		t.Fatal("cancelling receive confirmation should leave the purchase as a draft")
	}

	newPurchase := findButton(root, "New purchase")
	test.Tap(newPurchase)
	form := g.ui.win.Canvas().Overlays().Top()
	if form == nil || !hasText(form, "Supplier *") || !hasText(form, "Invoice number *") || !hasText(form, "Purchase date *") {
		t.Fatal("New purchase should open a labelled form")
	}
	test.Tap(findButton(form, "Cancel"))
}

func TestPurchaseStatusLabels(t *testing.T) {
	for _, tc := range []struct {
		status domain.PurchaseStatus
		want   string
	}{
		{domain.PurchaseDraft, "Draft"},
		{domain.PurchaseReceived, "Received"},
		{domain.PurchaseCancelled, "Cancelled"},
	} {
		if got := purchaseStatusLabel(tc.status); got != tc.want {
			t.Errorf("purchaseStatusLabel(%q) = %q, want %q", tc.status, got, tc.want)
		}
	}
	for _, tc := range []struct {
		status domain.PaymentStatus
		want   string
	}{
		{domain.PayUnpaid, "Unpaid"},
		{domain.PayPartial, "Partially paid"},
		{domain.PayPaid, "Paid"},
	} {
		if got := purchasePaymentLabel(tc.status); got != tc.want {
			t.Errorf("purchasePaymentLabel(%q) = %q, want %q", tc.status, got, tc.want)
		}
	}
}

func findStyledCell(root fyne.CanvasObject, row, col int) *styledCell {
	var found *styledCell
	walk(root, func(o fyne.CanvasObject) {
		if cell, ok := o.(*styledCell); ok && cell.row == row && cell.col == col {
			found = cell
		}
	})
	return found
}
