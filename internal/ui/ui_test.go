package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"
	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/database"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// walk visits every widget below o, including the hidden internals of widgets.
func walk(o fyne.CanvasObject, visit func(fyne.CanvasObject)) {
	if o == nil {
		return
	}
	visit(o)
	switch c := o.(type) {
	case *fyne.Container:
		for _, ch := range c.Objects {
			walk(ch, visit)
		}
	case *container.Scroll:
		walk(c.Content, visit)
	case fyne.Widget:
		for _, ch := range test.WidgetRenderer(c).Objects() {
			walk(ch, visit)
		}
	}
}

func findButton(root fyne.CanvasObject, prefix string) *widget.Button {
	var found *widget.Button
	walk(root, func(o fyne.CanvasObject) {
		if b, ok := o.(*widget.Button); ok && found == nil && strings.HasPrefix(b.Text, prefix) {
			found = b
		}
	})
	return found
}

// entryOf returns the underlying Fyne Entry for plain entries and wrappers
// such as shortcutEntry that embed one for keyboard handling.
func entryOf(o fyne.CanvasObject) *widget.Entry {
	switch e := o.(type) {
	case *widget.Entry:
		return e
	case *shortcutEntry:
		return e.entry
	}
	return nil
}

func findEntryByPlaceholder(root fyne.CanvasObject, prefix string) *widget.Entry {
	var found *widget.Entry
	walk(root, func(o fyne.CanvasObject) {
		if e := entryOf(o); e != nil && found == nil && strings.HasPrefix(e.PlaceHolder, prefix) {
			found = e
		}
	})
	return found
}

func allEntries(root fyne.CanvasObject) []*widget.Entry {
	var out []*widget.Entry
	walk(root, func(o fyne.CanvasObject) {
		if e := entryOf(o); e != nil {
			out = append(out, e)
		}
	})
	return out
}

func hasText(root fyne.CanvasObject, sub string) bool {
	ok := false
	walk(root, func(o fyne.CanvasObject) {
		switch v := o.(type) {
		case *widget.Label:
			if strings.Contains(v.Text, sub) {
				ok = true
			}
		case *widget.RichText:
			// Fyne 2.8 builds form labels from RichText.
			for _, seg := range v.Segments {
				if ts, isText := seg.(*widget.TextSegment); isText && strings.Contains(ts.Text, sub) {
					ok = true
				}
			}
		}
	})
	return ok
}

type guiEnv struct {
	t   *testing.T
	ctx context.Context
	app *application.App
	ui  *UI
}

func newGUI(t *testing.T) *guiEnv {
	t.Helper()
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "gui.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc := application.New(db, application.Options{DataDir: dir, Location: time.UTC, BcryptCost: bcrypt.MinCost, Demo: true})
	fa := test.NewApp()
	t.Cleanup(func() { test.NewApp() })
	u := New(fa, svc, "", false)
	u.win.Resize(fyne.NewSize(1280, 780))
	return &guiEnv{t: t, ctx: context.Background(), app: svc, ui: u}
}

func (g *guiEnv) content() fyne.CanvasObject { return g.ui.win.Content() }

func (g *guiEnv) setup(username, full, pw string) {
	g.t.Helper()
	root := g.content()
	entries := allEntries(root)
	if len(entries) != 4 {
		g.t.Fatalf("setup screen should have 4 entries, has %d", len(entries))
	}
	entries[0].SetText(username)
	entries[1].SetText(full)
	entries[2].SetText(pw)
	entries[3].SetText(pw)
	b := findButton(root, "Create administrator")
	if b == nil {
		g.t.Fatal("no Create administrator button")
	}
	test.Tap(b)
}

func (g *guiEnv) login(username, pw string) {
	g.t.Helper()
	root := g.content()
	user := findEntryByPlaceholder(root, "Username")
	pass := findEntryByPlaceholder(root, "Password")
	if user == nil || pass == nil {
		g.t.Fatal("login screen entries missing")
	}
	user.SetText(username)
	pass.SetText(pw)
	test.Tap(findButton(root, "Log in"))
}

func TestGUIFirstRunLoginAndEveryScreen(t *testing.T) {
	g := newGUI(t)

	// First run shows the setup screen; weak passwords are refused with a message.
	if need, _ := g.app.NeedsSetup(g.ctx); !need {
		t.Fatal("fresh database must need setup")
	}
	if !hasText(g.content(), "first run") {
		t.Fatal("setup screen not shown")
	}
	g.setup("owner", "The Owner", "weak")
	if need, _ := g.app.NeedsSetup(g.ctx); !need {
		t.Fatal("a weak password must not create the administrator")
	}
	g.setup("owner", "The Owner", "OwnerPass123")
	if need, _ := g.app.NeedsSetup(g.ctx); need {
		t.Fatal("administrator was not created")
	}

	// Wrong password keeps us on the login screen; the right one opens the app.
	g.login("owner", "WrongPass999")
	if g.ui.token != "" {
		t.Fatal("wrong password must not log in")
	}
	g.login("owner", "OwnerPass123")
	if g.ui.token == "" || g.ui.user.Username != "owner" {
		t.Fatal("login failed")
	}

	// An administrator sees every menu; every screen opens without crashing.
	want := []string{"dashboard", "pos", "sales", "customers", "medicines", "inventory", "suppliers", "purchases", "expenses", "cash", "reports", "users", "settings", "backup"}
	for _, k := range want {
		if _, ok := g.ui.navBtns[k]; !ok {
			t.Errorf("admin is missing menu %q", k)
		}
	}
	for _, k := range want {
		test.Tap(g.ui.navBtns[k])
		if g.ui.current != k || len(g.ui.content.Objects) == 0 {
			t.Errorf("screen %q did not open", k)
		}
		g.ui.win.Content().Refresh()
	}
}

func TestGUICheckoutAndCashierRestrictions(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token

	// Prepare stock through the real services.
	m, err := g.app.CreateMedicine(g.ctx, tok, domain.Medicine{Name: "Panadol", DosageForm: "Tablet", StockUnit: "tablet", Barcode: "5551234", ReorderThreshold: 5})
	must(t, err)
	sup, err := g.app.CreateSupplier(g.ctx, tok, domain.Supplier{Name: "Sup"})
	must(t, err)
	p, err := g.app.SaveDraftPurchase(g.ctx, tok, domain.Purchase{SupplierID: sup.ID, InvoiceNumber: "I1", PurchaseDate: g.app.Today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "B1", ExpiryDate: g.app.Today().AddDate(1, 0, 0), Quantity: 50, UnitCost: 100, UnitPrice: 250}}})
	must(t, err)
	_, err = g.app.ReceivePurchase(g.ctx, tok, p.ID)
	must(t, err)
	_, err = g.app.CreateUser(g.ctx, tok, "cash1", "Cashier One", "CashierPass1", domain.RoleCashier)
	must(t, err)

	// Cashier logs in through the GUI and only gets cashier menus.
	g.ui.logout()
	g.login("cash1", "CashierPass1")
	if g.ui.current != "pos" {
		t.Fatalf("cashiers start at the till, got %q", g.ui.current)
	}
	for _, k := range []string{"dashboard", "purchases", "users", "settings", "backup", "reports", "suppliers", "expenses"} {
		if _, ok := g.ui.navBtns[k]; ok {
			t.Errorf("cashier must not see menu %q", k)
		}
	}
	// Cashiers need customer accounts and the cash drawer for daily work.
	for _, k := range []string{"customers", "cash"} {
		if _, ok := g.ui.navBtns[k]; !ok {
			t.Errorf("cashier is missing menu %q", k)
		}
	}
	// Even calling the screen directly cannot bypass the permission check.
	g.ui.navigate("users")
	if g.ui.current == "users" {
		t.Error("cashier opened the users screen")
	}

	// Scan the barcode, enter the cash received, complete the sale.
	root := g.content()
	search := findEntryByPlaceholder(root, "Scan barcode")
	if search == nil {
		t.Fatal("no search box on the till")
	}
	search.SetText("5551234")
	search.OnSubmitted("5551234") // a barcode scanner types the code and presses Enter
	if !hasText(g.content(), "2.50") {
		t.Fatal("cart should show the price 2.50 after scanning")
	}
	// Scanning the same barcode again adds a second unit.
	search.SetText("5551234")
	search.OnSubmitted("5551234")
	cash := findEntryByPlaceholder(g.content(), "amount received")
	cash.SetText("10")
	if !hasText(g.content(), "Change due") {
		t.Error("change should be displayed")
	}
	btn := findButton(g.content(), "Complete sale (F9)")
	if btn == nil || btn.Disabled() {
		t.Fatal("complete sale button should be enabled with a valid cart")
	}
	test.Tap(btn)

	sales, err := g.app.ListSales(g.ctx, g.ui.token, repository.SaleFilter{})
	must(t, err)
	if len(sales) != 1 || sales[0].Total != money.Money(500) || sales[0].Payment.Change != money.Money(500) {
		t.Fatalf("sale not recorded as expected: %+v", sales)
	}
	var left int64
	if err := g.app.DB().QueryRow(`SELECT quantity FROM batches WHERE medicine_id = ?`, m.ID).Scan(&left); err != nil || left != 48 {
		t.Fatalf("stock = %d (%v), want 48", left, err)
	}
	// The receipt dialog is on screen.
	if top := g.ui.win.Canvas().Overlays().Top(); top == nil || !hasText(top, "RCT-000001") {
		t.Fatal("receipt dialog missing")
	}
	// The cart was emptied and a fresh checkout id will be used for the next customer.
	test.Tap(findButton(g.content(), "Complete sale (F9)"))
	if n, _ := g.app.ListSales(g.ctx, g.ui.token, repository.SaleFilter{}); len(n) != 1 {
		t.Fatalf("an empty cart must not create another sale, got %d sales", len(n))
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func testMoney(t *testing.T, s string) money.Money {
	t.Helper()
	m, err := money.Parse(s)
	must(t, err)
	return m
}
