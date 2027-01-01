package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
)

func TestInventoryStatusesAndAlertsUseWords(t *testing.T) {
	today := time.Date(2025, time.June, 10, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		batch     domain.Batch
		wantState string
		wantAlert string
	}{
		{
			name:      "available",
			batch:     domain.Batch{Status: domain.BatchAvailable, ExpiryDate: today.AddDate(0, 4, 0)},
			wantState: "Available",
		},
		{
			name:      "expired",
			batch:     domain.Batch{Status: domain.BatchAvailable, ExpiryDate: today.AddDate(0, 0, -1)},
			wantState: "Expired",
			wantAlert: "Expired: not sellable",
		},
		{
			name:      "quarantined",
			batch:     domain.Batch{Status: domain.BatchQuarantine, ExpiryDate: today.AddDate(0, 2, 0)},
			wantState: "Quarantined",
			wantAlert: "Quarantined: inspect",
		},
		{
			name:      "recalled",
			batch:     domain.Batch{Status: domain.BatchRecalled, ExpiryDate: today.AddDate(0, 2, 0)},
			wantState: "Recalled",
			wantAlert: "Recalled: not sellable",
		},
		{
			name:      "expiring soon",
			batch:     domain.Batch{Status: domain.BatchAvailable, ExpiryDate: today.AddDate(0, 0, 30)},
			wantState: "Available",
			wantAlert: "Expires soon",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := inventoryBatchStatus(tc.batch, today); got != tc.wantState {
				t.Errorf("status = %q, want %q", got, tc.wantState)
			}
			gotAlert, _ := inventoryBatchAlert(tc.batch, today, 90)
			if gotAlert != tc.wantAlert {
				t.Errorf("alert = %q, want %q", gotAlert, tc.wantAlert)
			}
		})
	}
}

func TestInventoryFiltersAndMoneyFormatting(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	seedMedicineFixture(t, g)
	test.Tap(g.ui.navBtns["inventory"])
	root := g.content()
	if g.ui.current != "inventory" {
		t.Fatalf("current screen = %q, want inventory", g.ui.current)
	}
	for _, label := range []string{"Inventory", "Search stock", "Filter", "Sales always use the batch that expires first"} {
		if !hasText(root, label) {
			t.Errorf("Inventory screen is missing %q", label)
		}
	}

	var table *dataTable
	var filter *widget.Select
	var search *widget.Entry
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 9 {
			table = candidate
		}
		if candidate, ok := o.(*widget.Select); ok && len(candidate.Options) == 5 {
			filter = candidate
		}
		if candidate, ok := o.(*widget.Entry); ok && candidate.PlaceHolder == "Search medicine, batch number or barcode..." {
			search = candidate
		}
	})
	if table == nil || len(table.rows) != 3 {
		t.Fatalf("expected three received stock batches, table=%v", table)
	}
	if filter == nil || search == nil {
		t.Fatal("inventory search and filter controls are missing")
	}
	for _, row := range table.rows {
		if row[5] != "Available" {
			t.Errorf("batch status = %q, want Available", row[5])
		}
		if row[6] != g.ui.fmtMoney(100) || row[7] != g.ui.fmtMoney(250) {
			t.Errorf("batch prices are not pharmacy-formatted: cost=%q price=%q", row[6], row[7])
		}
	}
	for _, label := range []string{"Adjust stock", "Release quarantine", "Recall batch", "Change price", "Stock movements for batch"} {
		button := findButton(root, label)
		if button == nil || !button.Disabled() {
			t.Errorf("%q should be present and disabled until a batch is selected", label)
		}
	}
	table.Select(widget.TableCellID{Row: 0, Col: 0})
	for _, label := range []string{"Adjust stock", "Release quarantine", "Recall batch", "Change price", "Stock movements for batch"} {
		button := findButton(root, label)
		if button == nil || button.Disabled() {
			t.Errorf("%q should enable after selecting a batch", label)
		}
	}

	filter.SetSelected("Expired")
	if table.Visible() || !hasText(root, "No stock matches these filters") {
		t.Fatal("an empty filter result should show the next-step empty state")
	}
	clear := findButton(root, "Clear filters")
	if clear == nil {
		t.Fatal("empty state should offer Clear filters")
	}
	test.Tap(clear)
	if filter.SelectedIndex() != 0 || search.Text != "" || !table.Visible() {
		t.Fatal("Clear filters should restore the default inventory list")
	}
}
