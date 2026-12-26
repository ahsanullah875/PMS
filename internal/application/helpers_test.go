package application

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/database"
	"pharmacy-pos/internal/money"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

// env is a complete, isolated application with a fresh temporary database,
// an admin, a cashier and a supplier.
type env struct {
	t          *testing.T
	ctx        context.Context
	app        *App
	clock      *fakeClock
	dir        string
	admin      string // session tokens
	cashier    string
	adminID    int64
	cashierID  int64
	supplierID int64
	invoiceSeq int
	subSeq     int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pharmacy.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	clock := &fakeClock{t: time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC)}
	app := New(db, Options{Now: clock.Now, Location: time.UTC, DataDir: dir, DBPath: dbPath, BcryptCost: bcrypt.MinCost})
	e := &env{t: t, ctx: context.Background(), app: app, clock: clock, dir: dir}

	admin, err := app.SetupAdmin(e.ctx, "admin", "Admin User", "AdminPass123")
	must(t, err)
	e.adminID = admin.ID
	sess, err := app.Login(e.ctx, "admin", "AdminPass123")
	must(t, err)
	e.admin = sess.Token
	c, err := app.CreateUser(e.ctx, e.admin, "cashier1", "Cashier One", "Cashier123", domain.RoleCashier)
	must(t, err)
	e.cashierID = c.ID
	cs, err := app.Login(e.ctx, "cashier1", "Cashier123")
	must(t, err)
	e.cashier = cs.Token
	sup, err := app.CreateSupplier(e.ctx, e.admin, domain.Supplier{Name: "Test Distributors"})
	must(t, err)
	e.supplierID = sup.ID
	return e
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func mustMoney(s string) money.Money {
	m, err := money.Parse(s)
	if err != nil {
		panic(err)
	}
	return m
}

func date(s string) time.Time {
	t, err := domain.ParseDate(s)
	if err != nil {
		panic(err)
	}
	return t
}

// medicine creates an active medicine.
func (e *env) medicine(name, barcode string) domain.Medicine {
	e.t.Helper()
	m, err := e.app.CreateMedicine(e.ctx, e.admin, domain.Medicine{
		Name: name, DosageForm: "Tablet", StockUnit: "tablet", Barcode: barcode, ReorderThreshold: 10,
	})
	must(e.t, err)
	return m
}

// stock receives `qty` units as a new batch through the real purchase workflow
// and returns the batch id.
func (e *env) stock(med domain.Medicine, batchNo, expiry string, qty int64, cost, price string) int64 {
	e.t.Helper()
	e.invoiceSeq++
	p, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: fmt.Sprintf("INV-%d", e.invoiceSeq), PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: med.ID, BatchNo: batchNo, ExpiryDate: date(expiry), Quantity: qty,
			UnitCost: mustMoney(cost), UnitPrice: mustMoney(price)}},
	})
	must(e.t, err)
	p, err = e.app.ReceivePurchase(e.ctx, e.admin, p.ID)
	must(e.t, err)
	return p.Items[0].BatchID
}

func (e *env) sell(token string, lines []CartLine, method domain.PaymentMethod, tendered string) (SaleResult, error) {
	e.subSeq++
	return e.app.CompleteSale(e.ctx, token, CompleteSaleRequest{
		SubmissionID: fmt.Sprintf("sub-%d", e.subSeq), Lines: lines, Method: method, Tendered: mustMoney(tendered),
	})
}

func (e *env) sellOK(lines []CartLine, tendered string) domain.Sale {
	e.t.Helper()
	r, err := e.sell(e.cashier, lines, domain.PayCash, tendered)
	must(e.t, err)
	return r.Sale
}

// batchQty reads a batch quantity straight from the database.
func (e *env) batchQty(batchID int64) int64 {
	e.t.Helper()
	var q int64
	if err := e.app.db.QueryRow(`SELECT quantity FROM batches WHERE id = ?`, batchID).Scan(&q); err != nil {
		e.t.Fatal(err)
	}
	return q
}

func (e *env) count(query string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := e.app.db.QueryRow(query, args...).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// jump moves the clock to a new date and logs the admin and cashier in again,
// because a long jump legitimately expires their sessions.
func (e *env) jump(t time.Time) {
	e.t.Helper()
	e.clock.t = t
	a, err := e.app.Login(e.ctx, "admin", "AdminPass123")
	must(e.t, err)
	c, err := e.app.Login(e.ctx, "cashier1", "Cashier123")
	must(e.t, err)
	e.admin, e.cashier = a.Token, c.Token
}
