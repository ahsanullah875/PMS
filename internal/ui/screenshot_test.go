package ui

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2/test"
	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
)

// TestScreenshots renders every screen to PNG files for a visual check. It
// only runs when SCREENSHOT_DIR is set, e.g. SCREENSHOT_DIR=/tmp/shots go test ./internal/ui -run Screenshots
func TestScreenshots(t *testing.T) {
	dir := os.Getenv("SCREENSHOT_DIR")
	if dir == "" {
		t.Skip("set SCREENSHOT_DIR to capture screenshots")
	}
	os.MkdirAll(dir, 0o755)
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token
	must(t, g.app.SeedDemoData(g.ctx, tok))
	meds, _ := g.app.ListMedicines(g.ctx, tok, "", false)
	for i := 0; i < 4; i++ {
		m := meds[i%len(meds)]
		_, err := g.app.CompleteSale(g.ctx, tok, application.CompleteSaleRequest{SubmissionID: string(rune('a'+i)) + "-shot",
			Lines: []application.CartLine{{MedicineID: m.ID, Quantity: int64(2 + i)}}, Method: domain.PayCash, Tendered: 100000})
		must(t, err)
	}
	// Give the customers screen representative accounts to show: a normal
	// credit customer, one at the limit, a cash-only account with a balance
	// (over limit), and an archived account.
	acme, err := g.app.CreateCustomer(g.ctx, tok, domain.Customer{Name: "Acme Clinic", Phone: "0300-1234567", CreditLimit: testMoney(t, "100")})
	must(t, err)
	atLimit, err := g.app.CreateCustomer(g.ctx, tok, domain.Customer{Name: "At Limit Clinic", Phone: "0321-7654321", CreditLimit: testMoney(t, "30")})
	must(t, err)
	cashOnly, err := g.app.CreateCustomer(g.ctx, tok, domain.Customer{Name: "Walk-in Cash Account", Phone: "", CreditLimit: testMoney(t, "50")})
	must(t, err)
	archived, err := g.app.CreateCustomer(g.ctx, tok, domain.Customer{Name: "Old Archived Clinic", Phone: "0333-0000000", CreditLimit: testMoney(t, "100")})
	must(t, err)
	creditSale := func(customerID int64, medicineID, qty int64, id string) {
		_, err := g.app.CompleteSale(g.ctx, tok, application.CompleteSaleRequest{SubmissionID: id,
			CustomerID: customerID, Lines: []application.CartLine{{MedicineID: medicineID, Quantity: qty}}})
		must(t, err)
	}
	var paraID, ibuID int64
	for _, m := range meds {
		switch m.Name {
		case "Paracetamol 500mg":
			paraID = m.ID
		case "Ibuprofen 400mg":
			ibuID = m.ID
		}
	}
	if paraID == 0 || ibuID == 0 {
		t.Fatal("demo medicines missing")
	}
	creditSale(acme.ID, paraID, 25, "acme-credit")        // 50.00 outstanding
	creditSale(atLimit.ID, paraID, 15, "at-limit-credit") // 30.00, at limit
	creditSale(cashOnly.ID, ibuID, 5, "cash-only-credit") // 20.00; limit lowered to 0
	cashOnly.CreditLimit = 0
	_, err = g.app.UpdateCustomer(g.ctx, tok, cashOnly)
	must(t, err)
	must(t, g.app.ArchiveCustomer(g.ctx, tok, archived.ID))
	g.ui.reloadSettings()
	for _, k := range []string{"dashboard", "pos", "sales", "customers", "medicines", "inventory", "suppliers", "purchases", "expenses", "cash", "reports", "users", "settings", "backup"} {
		test.Tap(g.ui.navBtns[k])
		if k == "pos" {
			s := findEntryByPlaceholder(g.content(), "Scan barcode")
			s.SetText("Parac")
			s.OnSubmitted("Parac")
			s.SetText("9000000000028")
			s.OnSubmitted("9000000000028")
			s.SetText("Parac")
		}
		img := g.ui.win.Canvas().Capture()
		f, err := os.Create(filepath.Join(dir, k+".png"))
		must(t, err)
		png.Encode(f, img)
		f.Close()
	}
}
