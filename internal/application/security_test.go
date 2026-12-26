package application

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/database"
	"pharmacy-pos/internal/infrastructure/repository"
)

func TestFirstRunSetupHappensOnce(t *testing.T) {
	e := newEnv(t)
	if need, _ := e.app.NeedsSetup(e.ctx); need {
		t.Fatal("setup must be finished after the first admin exists")
	}
	if _, err := e.app.SetupAdmin(e.ctx, "intruder", "Intruder", "Intruder123"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("setup must refuse to run twice: %v", err)
	}
	// On a really empty database setup validates its inputs; there is no default account.
	dir := t.TempDir()
	db, err := database.Open(filepath.Join(dir, "bare.db"))
	must(t, err)
	defer db.Close()
	bare := New(db, Options{DataDir: dir, BcryptCost: bcrypt.MinCost})
	if need, _ := bare.NeedsSetup(e.ctx); !need {
		t.Fatal("an empty database needs setup")
	}
	if _, err := bare.Login(e.ctx, "admin", "admin"); err == nil {
		t.Fatal("there must be no default account")
	}
	for _, c := range []struct{ user, name, pass string }{{"ab", "X", "Goodpass123"}, {"validuser", "", "Goodpass123"}, {"validuser", "X", "short"}, {"validuser", "X", "nodigitshere"}} {
		if _, err := bare.SetupAdmin(e.ctx, c.user, c.name, c.pass); err == nil {
			t.Errorf("setup accepted %+v", c)
		}
	}
	if _, err := bare.SetupAdmin(e.ctx, "owner", "Owner", "Ownerpass123"); err != nil {
		t.Fatalf("valid setup: %v", err)
	}
}

func TestPasswordsAreHashed(t *testing.T) {
	e := newEnv(t)
	var hash string
	must(t, e.app.db.QueryRow(`SELECT password_hash FROM users WHERE username = 'admin'`).Scan(&hash))
	if !strings.HasPrefix(hash, "$2") || strings.Contains(hash, "AdminPass123") {
		t.Fatalf("password is not stored as a bcrypt hash: %q", hash)
	}
	users, err := e.app.ListUsers(e.ctx, e.admin)
	must(t, err)
	for _, u := range users {
		if u.PasswordHash != "" {
			t.Fatal("ListUsers must not return password hashes")
		}
	}
}

func TestLoginFailures(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.Login(e.ctx, "admin", "wrong-password1"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := e.app.Login(e.ctx, "nobody", "Whatever123"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("unknown user must give the same error: %v", err)
	}
	if _, err := e.app.Login(e.ctx, "", ""); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("empty credentials: %v", err)
	}
	// Username matching is case-insensitive, passwords are not.
	if _, err := e.app.Login(e.ctx, "ADMIN", "AdminPass123"); err != nil {
		t.Fatalf("case-insensitive username: %v", err)
	}
	if _, err := e.app.Login(e.ctx, "admin", "adminpass123"); err == nil {
		t.Fatal("passwords are case-sensitive")
	}
	if e.count(`SELECT COUNT(*) FROM audit_logs WHERE action = 'auth.login_failed'`) < 3 {
		t.Fatal("failed logins must be audited")
	}
}

func TestLoginLockoutAfterRepeatedFailures(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < maxLoginFailures; i++ {
		e.app.Login(e.ctx, "cashier1", "bad-password-1")
	}
	// Even the correct password is refused while locked.
	if _, err := e.app.Login(e.ctx, "cashier1", "Cashier123"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("account should be locked: %v", err)
	}
	e.clock.advance(lockoutDuration + time.Second)
	if _, err := e.app.Login(e.ctx, "cashier1", "Cashier123"); err != nil {
		t.Fatalf("lock should expire: %v", err)
	}
}

func TestSessionsExpireAndEnd(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.ListMedicines(e.ctx, "not-a-real-token", "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("invalid token: %v", err)
	}
	if _, err := e.app.ListMedicines(e.ctx, "", "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("empty token: %v", err)
	}
	// Activity extends the session.
	e.clock.advance(20 * time.Minute)
	if _, err := e.app.ListMedicines(e.ctx, e.cashier, "", false); err != nil {
		t.Fatalf("still active: %v", err)
	}
	e.clock.advance(20 * time.Minute)
	if _, err := e.app.ListMedicines(e.ctx, e.cashier, "", false); err != nil {
		t.Fatalf("activity should have extended the session: %v", err)
	}
	// Idle for longer than the timeout.
	e.clock.advance(31 * time.Minute)
	if _, err := e.app.ListMedicines(e.ctx, e.cashier, "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("idle session must expire: %v", err)
	}
	// Logout ends a session immediately.
	s, _ := e.app.Login(e.ctx, "cashier1", "Cashier123")
	e.app.Logout(s.Token)
	if _, err := e.app.ListMedicines(e.ctx, s.Token, "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("logged-out token must stop working: %v", err)
	}
}

func TestCashierCannotUseAdminFunctions(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Guarded", "")
	b := e.stock(m, "G", "2027-12-31", 10, "1", "2")
	sale := e.sellOK([]CartLine{{m.ID, 1}}, "10")
	tok := e.cashier
	day := e.app.today()

	forbidden := map[string]func() error{
		"create medicine": func() error {
			_, err := e.app.CreateMedicine(e.ctx, tok, domain.Medicine{Name: "X", DosageForm: "Tablet", StockUnit: "tablet"})
			return err
		},
		"update medicine":  func() error { return e.app.UpdateMedicine(e.ctx, tok, m) },
		"archive medicine": func() error { return e.app.ArchiveMedicine(e.ctx, tok, m.ID) },
		"create supplier":  func() error { _, err := e.app.CreateSupplier(e.ctx, tok, domain.Supplier{Name: "S"}); return err },
		"list suppliers":   func() error { _, err := e.app.ListSuppliers(e.ctx, tok, "", false); return err },
		"save purchase":    func() error { _, err := e.app.SaveDraftPurchase(e.ctx, tok, domain.Purchase{}); return err },
		"receive purchase": func() error { _, err := e.app.ReceivePurchase(e.ctx, tok, 1); return err },
		"adjust stock":     func() error { return e.app.AdjustStock(e.ctx, tok, b, -1, "steal") },
		"recall batch":     func() error { return e.app.RecallBatch(e.ctx, tok, b, "x") },
		"set price":        func() error { return e.app.SetBatchPrice(e.ctx, tok, b, 1) },
		"process return": func() error {
			_, err := e.app.ProcessReturn(e.ctx, tok, ReturnRequest{SaleID: sale.ID, Reason: "x", Lines: []ReturnLine{{sale.Items[0].ID, 1}}})
			return err
		},
		"cancel sale":   func() error { _, err := e.app.CancelSale(e.ctx, tok, sale.ID, "x"); return err },
		"save settings": func() error { return e.app.SaveSettings(e.ctx, tok, domain.DefaultSettings()) },
		"list users":    func() error { _, err := e.app.ListUsers(e.ctx, tok); return err },
		"create user": func() error {
			_, err := e.app.CreateUser(e.ctx, tok, "evil", "Evil", "Evilpass123", domain.RoleAdmin)
			return err
		},
		"update user":      func() error { return e.app.UpdateUser(e.ctx, tok, e.cashierID, "Cashier", domain.RoleAdmin, true) },
		"reset password":   func() error { return e.app.ResetPassword(e.ctx, tok, e.adminID, "Hacked12345") },
		"create backup":    func() error { _, err := e.app.CreateBackup(e.ctx, tok); return err },
		"schedule restore": func() error { return e.app.ScheduleRestore(e.ctx, tok, "/tmp/x.db") },
		"dashboard":        func() error { _, err := e.app.Dashboard(e.ctx, tok); return err },
		"profit report":    func() error { _, err := e.app.ProfitReport(e.ctx, tok, day, day); return err },
		"stock report":     func() error { _, err := e.app.StockReport(e.ctx, tok, false); return err },
		"movement report":  func() error { _, err := e.app.StockMovementReport(e.ctx, tok, day, day, 0); return err },
		"audit log":        func() error { _, err := e.app.AuditLog(e.ctx, tok, repository.AuditFilter{}); return err },
		"approve restock":  func() error { return e.app.ApproveRestock(e.ctx, tok, b, "ok") },
		"supplier payment": func() error { return e.app.RecordSupplierPayment(e.ctx, tok, 1, 100) },
		"cancel purchase":  func() error { return e.app.CancelPurchase(e.ctx, tok, 1, "x") },
	}
	for name, call := range forbidden {
		if err := call(); !errors.Is(err, domain.ErrForbidden) {
			t.Errorf("%s: cashier should get ErrForbidden, got %v", name, err)
		}
	}
	// Nothing above had any effect.
	if e.batchQty(b) != 9 || e.count(`SELECT COUNT(*) FROM users`) != 2 {
		t.Fatal("forbidden operations changed data")
	}
	// What a cashier IS allowed to do.
	if _, err := e.app.ListMedicines(e.ctx, tok, "", false); err != nil {
		t.Errorf("cashier must be able to search medicines: %v", err)
	}
	if _, err := e.app.ListBatches(e.ctx, tok, repository.BatchFilter{}); err != nil {
		t.Errorf("cashier must be able to view inventory: %v", err)
	}
	if _, err := e.app.GetSettings(e.ctx, tok); err != nil {
		t.Errorf("cashier must be able to read settings: %v", err)
	}
	if _, err := e.sell(tok, []CartLine{{m.ID, 1}}, domain.PayCash, "10"); err != nil {
		t.Errorf("cashier must be able to sell: %v", err)
	}
}

func TestCashierCustomerRoleRestrictions(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("RoleMed", "")
	e.stock(m, "RM1", "2028-01-01", 20, "4", "10")

	c, err := e.app.CreateCustomer(e.ctx, e.admin, domain.Customer{Name: "Role Customer", CreditLimit: mustMoney("100")})
	must(t, err)
	_, err = e.creditSale(c.ID, []CartLine{{m.ID, 2}}) // owes 20
	must(t, err)
	before, err := e.app.GetCustomer(e.ctx, e.admin, c.ID)
	must(t, err)

	// Cashiers can view accounts, statements and record payments.
	if list, err := e.app.ListCustomers(e.ctx, e.cashier, "", false); err != nil || len(list) != 1 || list[0].ID != c.ID {
		t.Fatalf("cashier must be able to view customer accounts: list=%+v err=%v", list, err)
	}
	if got, err := e.app.GetCustomer(e.ctx, e.cashier, c.ID); err != nil || got.ID != c.ID {
		t.Fatalf("cashier must be able to open a customer account: %+v %v", got, err)
	}
	if _, err := e.app.CustomerStatement(e.ctx, e.cashier, c.ID); err != nil {
		t.Fatalf("cashier must be able to view a customer statement: %v", err)
	}
	if _, err := e.app.RecordCustomerPayment(e.ctx, e.cashier, c.ID, mustMoney("5"), domain.PayCash, "RCPT-ROLE", ""); err != nil {
		t.Fatalf("cashier must be able to record a customer payment: %v", err)
	}

	// Cashiers cannot create, edit, change credit limits or archive customers.
	if _, err := e.app.CreateCustomer(e.ctx, e.cashier, domain.Customer{Name: "Blocked"}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier create customer must be forbidden: %v", err)
	}
	tampered := before
	tampered.Name = "Tampered"
	tampered.CreditLimit = mustMoney("500")
	if _, err := e.app.UpdateCustomer(e.ctx, e.cashier, tampered); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier update customer / credit limit must be forbidden: %v", err)
	}
	if err := e.app.ArchiveCustomer(e.ctx, e.cashier, c.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier archive customer must be forbidden: %v", err)
	}
	after, err := e.app.GetCustomer(e.ctx, e.admin, c.ID)
	must(t, err)
	if after.Name != before.Name || after.CreditLimit != before.CreditLimit || !after.Active {
		t.Fatalf("forbidden cashier changes altered the customer: before=%+v after=%+v", before, after)
	}

	// Pharmacists can manage customer accounts and credit limits.
	_, err = e.app.CreateUser(e.ctx, e.admin, "pharmcust", "Pharmacist Customer", "PharmPass123", domain.RolePharmacist)
	must(t, err)
	sess, err := e.app.Login(e.ctx, "pharmcust", "PharmPass123")
	must(t, err)
	created, err := e.app.CreateCustomer(e.ctx, sess.Token, domain.Customer{Name: "Pharm Customer", CreditLimit: mustMoney("50")})
	must(t, err)
	created.CreditLimit = mustMoney("75")
	if _, err := e.app.UpdateCustomer(e.ctx, sess.Token, created); err != nil {
		t.Fatalf("pharmacist must be able to change credit limits: %v", err)
	}
	if err := e.app.ArchiveCustomer(e.ctx, sess.Token, created.ID); err != nil {
		t.Fatalf("pharmacist must be able to archive customers: %v", err)
	}
}

func TestCashierSeesOnlyOwnSales(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Visibility", "")
	e.stock(m, "V", "2027-12-31", 50, "1", "2")
	own := e.sellOK([]CartLine{{m.ID, 1}}, "10")
	adminSale, err := e.sell(e.admin, []CartLine{{m.ID, 1}}, domain.PayCash, "10")
	must(t, err)

	list, err := e.app.ListSales(e.ctx, e.cashier, repository.SaleFilter{})
	must(t, err)
	if len(list) != 1 || list[0].ID != own.ID {
		t.Fatalf("cashier must see only their own sales: %+v", list)
	}
	if _, err := e.app.GetSale(e.ctx, e.cashier, adminSale.Sale.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("opening another user's sale: %v", err)
	}
	if _, err := e.app.FindSaleByReceipt(e.ctx, e.cashier, adminSale.Sale.ReceiptNumber); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("finding another user's sale by receipt: %v", err)
	}
	if _, err := e.app.ReceiptText(e.ctx, e.cashier, adminSale.Sale.ID); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("receipt of another user's sale: %v", err)
	}
	all, _ := e.app.ListSales(e.ctx, e.admin, repository.SaleFilter{})
	if len(all) != 2 {
		t.Fatalf("admin must see all sales, got %d", len(all))
	}
	// Even if the cashier asks for someone else's sales explicitly, the filter is overridden.
	list, _ = e.app.ListSales(e.ctx, e.cashier, repository.SaleFilter{CashierID: e.adminID})
	if len(list) != 1 || list[0].CashierID != e.cashierID {
		t.Fatal("cashier filter override must be ignored")
	}
}

func TestDeactivatedUserLosesAccessImmediately(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.ListMedicines(e.ctx, e.cashier, "", false); err != nil {
		t.Fatal(err)
	}
	must(t, e.app.UpdateUser(e.ctx, e.admin, e.cashierID, "Cashier One", domain.RoleCashier, false))
	if _, err := e.app.ListMedicines(e.ctx, e.cashier, "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("a deactivated user's open session must stop working: %v", err)
	}
	if _, err := e.app.Login(e.ctx, "cashier1", "Cashier123"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("a deactivated user cannot log in: %v", err)
	}
}

func TestUserManagementRules(t *testing.T) {
	e := newEnv(t)
	if _, err := e.app.CreateUser(e.ctx, e.admin, "cashier1", "Dup", "Duppass123", domain.RoleCashier); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duplicate username: %v", err)
	}
	if _, err := e.app.CreateUser(e.ctx, e.admin, "weakling", "Weak", "weak", domain.RoleCashier); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("weak password: %v", err)
	}
	if _, err := e.app.CreateUser(e.ctx, e.admin, "badrole", "Bad", "Goodpass123", "superuser"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid role: %v", err)
	}
	// An admin cannot lock themselves out.
	if err := e.app.UpdateUser(e.ctx, e.admin, e.adminID, "Admin User", domain.RoleCashier, true); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("self-demotion must be refused: %v", err)
	}
	if err := e.app.UpdateUser(e.ctx, e.admin, e.adminID, "Admin User", domain.RoleAdmin, false); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("self-deactivation must be refused: %v", err)
	}
	// Password reset works and the old password stops working.
	must(t, e.app.ResetPassword(e.ctx, e.admin, e.cashierID, "Brandnew123"))
	if _, err := e.app.Login(e.ctx, "cashier1", "Cashier123"); err == nil {
		t.Fatal("old password still works")
	}
	if _, err := e.app.Login(e.ctx, "cashier1", "Brandnew123"); err != nil {
		t.Fatalf("new password: %v", err)
	}
	// Changing your own password needs the old one.
	s, _ := e.app.Login(e.ctx, "cashier1", "Brandnew123")
	if err := e.app.ChangeOwnPassword(e.ctx, s.Token, "wrong-old-pass1", "Another12345"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Fatalf("wrong old password: %v", err)
	}
	must(t, e.app.ChangeOwnPassword(e.ctx, s.Token, "Brandnew123", "Another12345"))
}

func TestSettingsValidationAndEffect(t *testing.T) {
	e := newEnv(t)
	s, _ := e.app.GetSettings(e.ctx, e.admin)
	bad := s
	bad.NearExpiryDays = 0
	if err := e.app.SaveSettings(e.ctx, e.admin, bad); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("invalid settings: %v", err)
	}
	bad = s
	bad.BackupDir = "/definitely/not/a/real/folder"
	if err := e.app.SaveSettings(e.ctx, e.admin, bad); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("nonexistent backup folder: %v", err)
	}
	s.PharmacyName, s.NearExpiryDays, s.ReceiptFooter = "Shifa Pharmacy", 30, "Get well soon"
	must(t, e.app.SaveSettings(e.ctx, e.admin, s))
	got, _ := e.app.GetSettings(e.ctx, e.cashier)
	if got.PharmacyName != "Shifa Pharmacy" || got.NearExpiryDays != 30 {
		t.Fatalf("settings not persisted: %+v", got)
	}
	pub, _ := e.app.PublicSettings(e.ctx)
	if pub.PharmacyName != "Shifa Pharmacy" || pub.TaxRateBP != 0 {
		t.Fatalf("public settings must only expose the name and currency: %+v", pub)
	}
}

func TestAuditTrailRecordsWhoDidWhat(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Audited", "")
	e.stock(m, "AU", "2027-12-31", 10, "1", "2")
	e.sellOK([]CartLine{{m.ID, 1}}, "10")
	logs, err := e.app.AuditLog(e.ctx, e.admin, repository.AuditFilter{})
	must(t, err)
	seen := map[string]string{}
	for _, l := range logs {
		seen[l.Action] = l.Username
	}
	for action, user := range map[string]string{"medicine.created": "admin", "purchase.received": "admin", "sale.completed": "cashier1", "user.created": "admin"} {
		if seen[action] != user {
			t.Errorf("audit %s by %q, want %q", action, seen[action], user)
		}
	}
}

func TestReportsReflectStoredRecords(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Profitable", "")
	e.stock(m, "PR", "2027-12-31", 100, "6.00", "10.00")
	sale := e.sellOK([]CartLine{{m.ID, 10}}, "100") // revenue 100, cost 60
	day := e.app.today()

	rows, err := e.app.DailySalesReport(e.ctx, e.admin, day, day)
	must(t, err)
	if len(rows) != 1 || rows[0].SalesCount != 1 || rows[0].Total != mustMoney("100") || rows[0].Date != "2026-10-22" {
		t.Fatalf("daily sales wrong: %+v", rows)
	}
	p, err := e.app.ProfitReport(e.ctx, e.admin, day, day)
	must(t, err)
	if p.NetRevenue != mustMoney("100") || p.CostOfGoodsSold != mustMoney("60") || p.GrossProfit != mustMoney("40") || p.CashReceived != mustMoney("100") {
		t.Fatalf("profit wrong: %+v", p)
	}
	// After returning 4 units the profit report reflects it (net revenue 60, cost 36, profit 24).
	_, err = e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "r", Lines: []ReturnLine{{sale.Items[0].ID, 4}}})
	must(t, err)
	p, _ = e.app.ProfitReport(e.ctx, e.admin, day, day)
	if p.RefundsNet != mustMoney("40") || p.NetRevenue != mustMoney("60") || p.CostOfGoodsSold != mustMoney("36") || p.GrossProfit != mustMoney("24") {
		t.Fatalf("profit after return wrong: %+v", p)
	}
	byMed, _ := e.app.SalesByMedicineReport(e.ctx, e.admin, day, day)
	if len(byMed) != 1 || byMed[0].UnitsSold != 10 || byMed[0].UnitsReturned != 4 {
		t.Fatalf("sales by medicine wrong: %+v", byMed)
	}
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	// on hand: 90 sellable (cost 6) + 4 quarantined (cost 6) = 94 x 6.00 = 564.00 at cost
	if stock[0].SellableQty != 90 || stock[0].ValueAtCost != mustMoney("564") || stock[0].ValueAtPrice != mustMoney("900") {
		t.Fatalf("stock valuation wrong: %+v", stock[0])
	}
	// A day with no sales has no rows and no invented numbers.
	other := day.AddDate(0, 0, -3)
	if rows, _ := e.app.DailySalesReport(e.ctx, e.admin, other, other); len(rows) != 0 {
		t.Fatalf("report invented data: %+v", rows)
	}
	if _, err := e.app.DailySalesReport(e.ctx, e.admin, day, day.AddDate(0, 0, -1)); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reversed date range: %v", err)
	}
}

func TestDashboardCounts(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("DashMed", "")
	e.stock(m, "D1", "2028-01-01", 3, "1", "2")  // low: 3 + 20 sellable? see below
	e.stock(m, "D2", "2026-11-15", 20, "1", "2") // near expiry
	e.sellOK([]CartLine{{m.ID, 2}}, "10")
	e.sellOK([]CartLine{{m.ID, 1}}, "10")

	d, err := e.app.Dashboard(e.ctx, e.admin)
	must(t, err)
	if d.TodaySalesCount != 2 || d.TodayTotal != mustMoney("6") {
		t.Fatalf("today: %d sales, total %s", d.TodaySalesCount, d.TodayTotal)
	}
	if d.NearExpiryBatches != 1 || d.ExpiredBatches != 0 || len(d.Trend) != 7 || len(d.Recent) != 2 {
		t.Fatalf("dashboard wrong: %+v", d)
	}
	e.jump(date("2026-11-20"))
	d, _ = e.app.Dashboard(e.ctx, e.admin)
	if d.ExpiredBatches != 1 || d.NearExpiryBatches != 0 || d.TodaySalesCount != 0 {
		t.Fatalf("dashboard after time passes: %+v", d)
	}
}

func TestCSVExportEscapesFormulas(t *testing.T) {
	var buf bytes.Buffer
	err := WriteCSV(&buf, Table{Columns: []string{"Name", "Amount"}, Rows: [][]string{
		{"=HYPERLINK(\"http://evil\")", "-12.50"}, {"+cmd", "1,234.00"}, {"@SUM(A1)", "5"}, {"\t=cmd", "1"}, {"\r+cmd", "2"}, {"Normal, with comma", "0.00"}}})
	must(t, err)
	out := buf.String()
	for _, bad := range []string{"\n=HYPERLINK", "\n+cmd", "\n@SUM", "\n\t=cmd", "\n\"\t=cmd", "\n\r+cmd"} {
		if strings.Contains(out, bad) {
			t.Errorf("unescaped formula in CSV: %q\n%s", bad, out)
		}
	}
	if !strings.Contains(out, "-12.50") || !strings.Contains(out, `"Normal, with comma"`) {
		t.Errorf("CSV content wrong:\n%s", out)
	}
}

func TestReportTablesHaveConsistentColumns(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Tab", "")
	e.stock(m, "T", "2027-12-31", 10, "1", "2")
	e.sellOK([]CartLine{{m.ID, 2}}, "10")
	day := e.app.today()
	rows, _ := e.app.DailySalesReport(e.ctx, e.admin, day, day)
	tables := []Table{DailySalesTable(rows)}
	sales, _ := e.app.SalesHistoryReport(e.ctx, e.admin, day, day, "")
	tables = append(tables, SalesHistoryTable(sales, time.UTC))
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	tables = append(tables, StockTable(stock), LowStockTable(stock))
	p, _ := e.app.ProfitReport(e.ctx, e.admin, day, day)
	tables = append(tables, ProfitTable(p))
	for _, tb := range tables {
		for _, r := range tb.Rows {
			if len(r) != len(tb.Columns) {
				t.Errorf("%s: row has %d cells for %d columns", tb.Title, len(r), len(tb.Columns))
			}
		}
	}
}
