package ui

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/database"
)

func TestPOSStockStatusesKeyboardEditingAndClearConfirmation(t *testing.T) {
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "pos.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	fyneApp := test.NewApp()
	t.Cleanup(func() { test.NewApp() })
	app := application.New(db, application.Options{DataDir: dir, Location: time.UTC, BcryptCost: bcrypt.MinCost, Demo: true})
	g := &guiEnv{t: t, ctx: context.Background(), app: app, ui: New(fyneApp, app, "", false)}
	g.ui.win.Resize(fyne.NewSize(1280, 780))
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")

	tok := g.ui.token
	createMedicine := func(name, brand, barcode string) domain.Medicine {
		m, err := g.app.CreateMedicine(g.ctx, tok, domain.Medicine{
			Name: name, Brand: brand, DosageForm: "Tablet", StockUnit: "tablet", Barcode: barcode,
		})
		must(t, err)
		return m
	}
	expired := createMedicine("ExpiredProbe", "SearchBrand", "9001112223011")
	createMedicine("EmptyProbe", "", "9001112223012")
	available := createMedicine("KeyboardProbe", "", "9001112223013")

	nowText := g.app.Today().Format(time.RFC3339)
	insertBatch := func(m domain.Medicine, batchNo string, expiry time.Time, qty int64) {
		_, err := db.Exec(`INSERT INTO batches
			(medicine_id, batch_no, expiry_date, unit_cost, unit_price, quantity, status, created_at, updated_at)
			VALUES (?, ?, ?, 100, 250, ?, 'available', ?, ?)`,
			m.ID, batchNo, expiry.Format(domain.DateLayout), qty, nowText, nowText)
		must(t, err)
	}
	insertBatch(expired, "EXPIRED-POS", g.app.Today().AddDate(0, 0, -1), 5)
	insertBatch(available, "AVAILABLE-POS", g.app.Today().AddDate(0, 1, 0), 10)

	g.ui.navigate("pos")
	search := findEntryByPlaceholder(g.content(), "Scan barcode")
	if search == nil || g.ui.win.Canvas().Focused() != search {
		t.Fatal("POS search should be focused when the screen opens")
	}
	findResults := func() *dataTable {
		var results *dataTable
		walk(g.content(), func(o fyne.CanvasObject) {
			if table, ok := o.(*dataTable); ok && len(table.cols) == 4 && table.cols[3] == "Stock" {
				results = table
			}
		})
		return results
	}
	for _, tc := range []struct {
		search, want string
	}{
		{"ExpiredProbe", "Expired"},
		{"SearchBrand", "Expired"},
		{"EmptyProbe", "Out of stock"},
	} {
		search.SetText(tc.search)
		results := findResults()
		if results == nil || len(results.rows) != 1 || results.rows[0][3] != tc.want {
			t.Fatalf("POS search %q status = %v, want %q", tc.search, results, tc.want)
		}
	}

	search.SetText(available.Barcode)
	search.OnSubmitted(available.Barcode)
	if len(g.ui.posCart) != 1 || search.Text != "" || g.ui.win.Canvas().Focused() != search {
		t.Fatal("adding a scanned item should clear the search and return focus to it")
	}
	var cart *dataTable
	walk(g.content(), func(o fyne.CanvasObject) {
		if table, ok := o.(*dataTable); ok && len(table.cols) == 4 && table.cols[1] == "Qty" {
			cart = table
		}
	})
	if cart == nil {
		t.Fatal("cart table not found")
	}
	cart.Select(widget.TableCellID{Row: 0, Col: 0})
	g.ui.win.Canvas().Focus(cart)
	cart.TypedKey(&fyne.KeyEvent{Name: fyne.KeyEnter})
	quantityDialog := g.ui.win.Canvas().Overlays().Top()
	if quantityDialog == nil || !hasText(quantityDialog, "Set quantity") {
		t.Fatal("Enter on a cart row should open the quantity editor")
	}
	entries := allEntries(quantityDialog)
	if len(entries) == 0 || g.ui.win.Canvas().Focused() != entries[0] {
		t.Fatal("quantity editor should focus its entry")
	}
	test.Tap(findButton(quantityDialog, "Cancel"))

	test.Tap(findButton(g.content(), "Clear cart"))
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || findButton(confirmation, "Clear cart") == nil {
		t.Fatal("clear-cart confirmation button should name the action")
	}
	test.Tap(findButton(confirmation, "Cancel"))
	if len(g.ui.posCart) != 1 {
		t.Fatal("cancelling clear cart must preserve the cart")
	}
}

func TestPOSStockLabelWords(t *testing.T) {
	for _, tc := range []struct {
		sellable int64
		unit     string
		expired  bool
		want     string
	}{
		{0, "tablet", true, "Expired"},
		{0, "tablet", false, "Out of stock"},
		{5, "tablet", true, "5 tablet, Expired"},
		{5, "tablet", false, "5 tablet"},
	} {
		if got := posStockLabel(tc.sellable, tc.unit, tc.expired); got != tc.want {
			t.Errorf("posStockLabel(%d, %q, %t) = %q, want %q", tc.sellable, tc.unit, tc.expired, got, tc.want)
		}
	}
}
