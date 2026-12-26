package application

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

// creditSale is a sale with no money handed over: the whole total is charged
// to the customer's account. This is exactly what the POS submits when a
// cashier selects a customer and takes no payment.
func (e *env) creditSale(customerID int64, lines []CartLine) (SaleResult, error) {
	e.subSeq++
	return e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
		SubmissionID: fmt.Sprintf("credit-%d", e.subSeq), CustomerID: customerID, Lines: lines,
	})
}

func TestCreditSalesAndCustomerPayments(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Credit Med", "")
	e.stock(m, "CR1", "2028-01-01", 30, "4", "10")
	c, err := e.app.CreateCustomer(e.ctx, e.admin, domain.Customer{Name: "Acme Clinic", Phone: "0300-1234567", CreditLimit: mustMoney("100")})
	must(t, err)
	session, err := e.app.OpenCashSession(e.ctx, e.cashier, 0, "test shift")
	must(t, err)

	// A walk-in customer cannot leave a balance: there is nobody to collect it from.
	if _, err := e.sell(e.cashier, []CartLine{{m.ID, 1}}, "", "0"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("walk-in credit must be rejected: %v", err)
	}

	first, err := e.creditSale(c.ID, []CartLine{{m.ID, 5}}) // 5 x 10 = 50
	must(t, err)
	s := first.Sale
	if s.CustomerID != c.ID || s.CustomerName != "Acme Clinic" || s.Total != mustMoney("50") ||
		s.AmountPaid != 0 || s.DueAmount != mustMoney("50") || s.PaymentStatus != domain.SaleDue {
		t.Fatalf("credit sale stored wrong: %+v", s)
	}
	got, err := e.app.GetCustomer(e.ctx, e.admin, c.ID)
	must(t, err)
	if got.Outstanding != mustMoney("50") || got.AvailableCredit() != mustMoney("50") {
		t.Fatalf("outstanding=%s available=%s", got.Outstanding, got.AvailableCredit())
	}
	text, err := e.app.ReceiptText(e.ctx, e.cashier, s.ID)
	must(t, err)
	for _, want := range []string{"Customer: Acme Clinic", "BALANCE DUE", "50.00"} {
		if !strings.Contains(text, want) {
			t.Errorf("credit receipt is missing %q:\n%s", want, text)
		}
	}

	// The limit is enforced by the service, not just the POS screen.
	if _, err := e.creditSale(c.ID, []CartLine{{m.ID, 6}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("credit above the limit must be rejected: %v", err)
	}

	// A partial payment reduces the oldest debt and updates the sale.
	if _, err := e.app.RecordCustomerPayment(e.ctx, e.cashier, c.ID, mustMoney("20"), domain.PayCash, "RCPT-1", ""); err != nil {
		t.Fatalf("record payment: %v", err)
	}
	statement, err := e.app.CustomerStatement(e.ctx, e.admin, c.ID)
	must(t, err)
	if len(statement.Payments) != 1 || statement.Payments[0].CashSessionID != session.ID {
		t.Fatalf("statement payments missing cash session: %+v", statement.Payments)
	}
	s, err = e.app.GetSale(e.ctx, e.cashier, s.ID)
	must(t, err)
	if s.AmountPaid != mustMoney("20") || s.DueAmount != mustMoney("30") || s.PaymentStatus != domain.SalePartial {
		t.Fatalf("payment allocation wrong: paid=%s due=%s status=%s", s.AmountPaid, s.DueAmount, s.PaymentStatus)
	}
	if _, err := e.app.RecordCustomerPayment(e.ctx, e.cashier, c.ID, mustMoney("31"), domain.PayCash, "", ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment must be refused (no store credit): %v", err)
	}
	if err := e.app.ArchiveCustomer(e.ctx, e.admin, c.ID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a customer who still owes money must not be archived: %v", err)
	}

	// Settle the rest; the sale is paid and the account can be archived.
	if _, err := e.app.RecordCustomerPayment(e.ctx, e.cashier, c.ID, mustMoney("30"), domain.PayCard, "CARD-9", ""); err != nil {
		t.Fatalf("settle account: %v", err)
	}
	s, err = e.app.GetSale(e.ctx, e.cashier, s.ID)
	must(t, err)
	if s.DueAmount != 0 || s.PaymentStatus != domain.SalePaid {
		t.Fatalf("sale should be paid after settlement: due=%s status=%s", s.DueAmount, s.PaymentStatus)
	}
	if err := e.app.ArchiveCustomer(e.ctx, e.admin, c.ID); err != nil {
		t.Fatalf("archive settled customer: %v", err)
	}
	if _, err := e.creditSale(c.ID, []CartLine{{m.ID, 1}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("archived customer must not buy on credit: %v", err)
	}
}

func TestSplitPayments(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Split Med", "")
	b := e.stock(m, "SP1", "2028-01-01", 10, "4", "10")

	e.subSeq++
	r, err := e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
		SubmissionID: "split-1",
		Lines:        []CartLine{{m.ID, 3}}, // total 30
		Payments: []PaymentRequest{
			{Method: domain.PayCash, Amount: mustMoney("10"), Tendered: mustMoney("20")},
			{Method: domain.PayCard, Amount: mustMoney("20"), Tendered: mustMoney("20"), Reference: "AUTH-77"},
		},
	})
	must(t, err)
	s := r.Sale
	if s.Total != mustMoney("30") || s.AmountPaid != mustMoney("30") || s.DueAmount != 0 || s.PaymentStatus != domain.SalePaid {
		t.Fatalf("split sale totals wrong: %+v", s)
	}
	if len(s.Payments) != 2 || s.Payments[0].Method != domain.PayCash || s.Payments[1].Method != domain.PayCard {
		t.Fatalf("split payments not stored: %+v", s.Payments)
	}
	if s.Payments[0].Change != mustMoney("10") || s.Payments[1].Reference != "AUTH-77" {
		t.Fatalf("payment details wrong: %+v", s.Payments)
	}
	if n := e.count(`SELECT COUNT(*) FROM payments WHERE sale_id = ?`, s.ID); n != 2 {
		t.Fatalf("expected 2 payment rows, got %d", n)
	}
	text, err := e.app.ReceiptText(e.ctx, e.cashier, s.ID)
	must(t, err)
	for _, want := range []string{"Paid by cash", "Paid by card", "30.00"} {
		if !strings.Contains(text, want) {
			t.Errorf("split-payment receipt is missing %q:\n%s", want, text)
		}
	}

	// Overpaying across several tenders is refused and changes nothing.
	e.subSeq++
	_, err = e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
		SubmissionID: "split-over",
		Lines:        []CartLine{{m.ID, 3}},
		Payments: []PaymentRequest{
			{Method: domain.PayCash, Amount: mustMoney("20"), Tendered: mustMoney("20")},
			{Method: domain.PayCard, Amount: mustMoney("20"), Tendered: mustMoney("20")},
		},
	})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment must be rejected: %v", err)
	}
	// A non-cash tender must match the amount applied exactly.
	e.subSeq++
	_, err = e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
		SubmissionID: "split-card",
		Lines:        []CartLine{{m.ID, 3}},
		Payments:     []PaymentRequest{{Method: domain.PayCard, Amount: mustMoney("30"), Tendered: mustMoney("29")}},
	})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("non-cash tender mismatch must be rejected: %v", err)
	}
	if e.batchQty(b) != 7 {
		t.Fatalf("refused split payments changed stock: %d", e.batchQty(b))
	}
}

func TestHeldSalesResumeOnce(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Held Med", "")
	b := e.stock(m, "H1", "2028-01-01", 5, "1", "2")

	h, err := e.app.HoldSale(e.ctx, e.cashier, []CartLine{{m.ID, 2}}, mustMoney("0.50"), 0, "customer at the ATM")
	must(t, err)
	if h.HoldNumber == "" || h.CashierID != e.cashierID {
		t.Fatalf("hold not stored: %+v", h)
	}
	if e.batchQty(b) != 5 {
		t.Fatal("holding a cart must not reserve or deduct stock")
	}
	list, err := e.app.ListHeldSales(e.ctx, e.cashier)
	must(t, err)
	if len(list) != 1 || list[0].ID != h.ID {
		t.Fatalf("held sales list wrong: %+v", list)
	}

	resumed, err := e.app.ResumeHeldSale(e.ctx, e.cashier, h.ID)
	must(t, err)
	if len(resumed.Cart) != 1 || resumed.Cart[0].MedicineID != m.ID || resumed.Cart[0].Quantity != 2 {
		t.Fatalf("resumed cart wrong: %+v", resumed.Cart)
	}
	if resumed.Discount != mustMoney("0.50") || resumed.Notes != "customer at the ATM" {
		t.Fatalf("hold details lost: %+v", resumed)
	}
	if _, err := e.app.ResumeHeldSale(e.ctx, e.cashier, h.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("the same hold must not be resumed twice: %v", err)
	}
	list, err = e.app.ListHeldSales(e.ctx, e.cashier)
	must(t, err)
	if len(list) != 0 {
		t.Fatalf("resumed hold still listed: %+v", list)
	}

	h2, err := e.app.HoldSale(e.ctx, e.cashier, []CartLine{{m.ID, 1}}, 0, 0, "")
	must(t, err)
	if err := e.app.DeleteHeldSale(e.ctx, e.cashier, h2.ID); err != nil {
		t.Fatalf("delete hold: %v", err)
	}
	list, _ = e.app.ListHeldSales(e.ctx, e.cashier)
	if len(list) != 0 {
		t.Fatalf("deleted hold still listed: %+v", list)
	}
}

func TestExpensesAffectProfitAndPermissions(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Expense Med", "")
	e.stock(m, "E1", "2028-01-01", 10, "4", "10")
	e.sellOK([]CartLine{{m.ID, 2}}, "20") // revenue 20, cost 8, gross profit 12

	if _, err := e.app.CreateExpense(e.ctx, e.cashier, domain.Expense{
		Category: "Rent", Amount: mustMoney("5"), ExpenseDate: e.app.today(), PaymentMethod: domain.PayCash,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashiers must not record expenses: %v", err)
	}
	exp, err := e.app.CreateExpense(e.ctx, e.admin, domain.Expense{
		Category: "Rent", Description: "October rent", Amount: mustMoney("5"),
		ExpenseDate: e.app.today(), PaymentMethod: domain.PayCash,
	})
	must(t, err)
	if exp.ID == 0 {
		t.Fatal("expense not saved")
	}
	list, err := e.app.ListExpenses(e.ctx, e.admin, repository.ExpenseFilter{From: e.app.today(), To: e.app.today()})
	must(t, err)
	if len(list) != 1 || list[0].Amount != mustMoney("5") {
		t.Fatalf("expense list wrong: %+v", list)
	}
	if _, err := e.app.ListExpenses(e.ctx, e.cashier, repository.ExpenseFilter{}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashiers must not list expenses: %v", err)
	}

	p, err := e.app.ProfitReport(e.ctx, e.admin, e.app.today(), e.app.today())
	must(t, err)
	if p.GrossProfit != mustMoney("12") || p.Expenses != mustMoney("5") || p.NetProfit != mustMoney("7") {
		t.Fatalf("profit after expenses wrong: gross=%s expenses=%s net=%s", p.GrossProfit, p.Expenses, p.NetProfit)
	}

	exp.Amount = mustMoney("6")
	updated, err := e.app.UpdateExpense(e.ctx, e.admin, exp)
	must(t, err)
	if updated.Amount != mustMoney("6") {
		t.Fatalf("expense update lost: %+v", updated)
	}
	if err := e.app.DeleteExpense(e.ctx, e.admin, exp.ID); err != nil {
		t.Fatalf("delete expense: %v", err)
	}
	list, _ = e.app.ListExpenses(e.ctx, e.admin, repository.ExpenseFilter{})
	if len(list) != 0 {
		t.Fatalf("deleted expense still listed: %+v", list)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_logs WHERE action IN ('expense.created','expense.updated','expense.deleted')`); n != 3 {
		t.Fatalf("expense audit trail has %d rows, want 3", n)
	}
}

func TestSupplierReturnsPreserveInvoiceAndStock(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Returned Med", "")
	p, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: "INV-PR-1", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "PR-B1", ExpiryDate: date("2028-01-01"),
			Quantity: 10, UnitCost: mustMoney("4"), UnitPrice: mustMoney("8")}},
	})
	must(t, err)
	p, err = e.app.ReceivePurchase(e.ctx, e.admin, p.ID)
	must(t, err)
	item, batch := p.Items[0], p.Items[0].BatchID

	req := PurchaseReturnRequest{PurchaseID: p.ID, Reason: "damaged in transit", RefundMethod: "credit",
		Lines: []domain.PurchaseReturnLine{{PurchaseItemID: item.ID, Quantity: 3}}}
	if _, err := e.app.ReturnToSupplier(e.ctx, e.cashier, req); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashiers must not return stock to a supplier: %v", err)
	}

	pr, err := e.app.ReturnToSupplier(e.ctx, e.admin, req)
	must(t, err)
	if pr.RefundAmount != mustMoney("12") || pr.RefundMethod != "credit" || len(pr.Items) != 1 {
		t.Fatalf("credit note wrong: %+v", pr)
	}
	if e.batchQty(batch) != 7 {
		t.Fatalf("batch quantity after credit return = %d, want 7", e.batchQty(batch))
	}
	full, err := e.app.GetPurchase(e.ctx, e.admin, p.ID)
	must(t, err)
	if full.Total != mustMoney("40") || full.ReturnedAmount != mustMoney("12") ||
		full.AmountPaid != 0 || full.Balance() != mustMoney("28") {
		t.Fatalf("purchase after credit return wrong: total=%s returned=%s paid=%s balance=%s",
			full.Total, full.ReturnedAmount, full.AmountPaid, full.Balance())
	}

	// More than the invoice line cannot go back, even across repeated requests.
	over := PurchaseReturnRequest{PurchaseID: p.ID, Reason: "too many", RefundMethod: "credit",
		Lines: []domain.PurchaseReturnLine{{PurchaseItemID: item.ID, Quantity: 8}}}
	if _, err := e.app.ReturnToSupplier(e.ctx, e.admin, over); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("over-return must be rejected: %v", err)
	}
	if e.batchQty(batch) != 7 {
		t.Fatal("a refused supplier return must not change stock")
	}

	// A cash refund above AmountPaid must be refused (use "credit" instead).
	cashReq := PurchaseReturnRequest{PurchaseID: p.ID, Reason: "wrong strength", RefundMethod: "cash",
		Reference: "CN-2", Lines: []domain.PurchaseReturnLine{{PurchaseItemID: item.ID, Quantity: 2}}}
	if _, err := e.app.ReturnToSupplier(e.ctx, e.admin, cashReq); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("cash refund above amount paid must be rejected: %v", err)
	}
	// Pay Rs 10 against the Rs 28 remaining balance, then return 2 units (Rs 8) for cash.
	must(t, e.app.RecordSupplierPayment(e.ctx, e.admin, p.ID, mustMoney("10")))
	pr2, err := e.app.ReturnToSupplier(e.ctx, e.admin, cashReq)
	must(t, err)
	if pr2.RefundAmount != mustMoney("8") {
		t.Fatalf("cash refund amount = %s, want 8.00", pr2.RefundAmount)
	}
	if e.batchQty(batch) != 5 {
		t.Fatalf("batch quantity after cash return = %d, want 5", e.batchQty(batch))
	}
	full, _ = e.app.GetPurchase(e.ctx, e.admin, p.ID)
	// Kept 5 units (20), returned 5 units (20), net cash paid = 10 - 8 = 2 -> still owe 18.
	if full.ReturnedAmount != mustMoney("20") || full.AmountPaid != mustMoney("2") || full.Balance() != mustMoney("18") {
		t.Fatalf("purchase after cash return wrong: returned=%s paid=%s balance=%s", full.ReturnedAmount, full.AmountPaid, full.Balance())
	}
	if n := e.count(`SELECT COUNT(*) FROM supplier_payments WHERE amount = ? AND kind = 'refund'`, -int64(mustMoney("8"))); n != 1 {
		t.Fatalf("expected one supplier refund ledger entry, got %d", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind = 'purchase_return'`); n != 2 {
		t.Fatalf("expected 2 purchase_return movements, got %d", n)
	}
	returns, err := e.app.ListPurchaseReturns(e.ctx, e.admin, repository.PurchaseReturnFilter{})
	must(t, err)
	if len(returns) != 2 {
		t.Fatalf("purchase return history has %d rows, want 2", len(returns))
	}

	// A draft invoice has no stock to send back.
	draft, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: "INV-PR-DRAFT", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "PR-B2", ExpiryDate: date("2028-01-01"),
			Quantity: 1, UnitCost: mustMoney("4"), UnitPrice: mustMoney("8")}},
	})
	must(t, err)
	if _, err := e.app.ReturnToSupplier(e.ctx, e.admin, PurchaseReturnRequest{
		PurchaseID: draft.ID, Reason: "draft", RefundMethod: "credit",
		Lines: []domain.PurchaseReturnLine{{PurchaseItemID: draft.Items[0].ID, Quantity: 1}},
	}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a draft purchase cannot be returned: %v", err)
	}
}

func TestSupplierReturnCreditUsesInvoiceNetValue(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Discounted Med", "")
	e.invoiceSeq++
	p, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: "INV-NET-1", PurchaseDate: e.app.today(),
		Discount: mustMoney("20"), AdditionalCosts: mustMoney("5"),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "NET-B1", ExpiryDate: date("2028-01-01"),
			Quantity: 10, UnitCost: mustMoney("10"), UnitPrice: mustMoney("15")}},
	})
	must(t, err)
	p, err = e.app.ReceivePurchase(e.ctx, e.admin, p.ID)
	must(t, err)
	if p.Subtotal != mustMoney("100") || p.Total != mustMoney("85") {
		t.Fatalf("purchase totals wrong: subtotal=%s total=%s", p.Subtotal, p.Total)
	}
	item := p.Items[0]

	first, err := e.app.ReturnToSupplier(e.ctx, e.admin, PurchaseReturnRequest{
		PurchaseID: p.ID, Reason: "damaged", RefundMethod: "credit",
		Lines: []domain.PurchaseReturnLine{{PurchaseItemID: item.ID, Quantity: 3}},
	})
	must(t, err)
	if first.RefundAmount != mustMoney("25.50") {
		t.Fatalf("first credit note = %s, want 25.50 (share of net invoice total)", first.RefundAmount)
	}
	got, err := e.app.GetPurchase(e.ctx, e.admin, p.ID)
	must(t, err)
	if got.ReturnedAmount != mustMoney("25.50") || got.Balance() != mustMoney("59.50") {
		t.Fatalf("after partial return: returned=%s balance=%s", got.ReturnedAmount, got.Balance())
	}

	second, err := e.app.ReturnToSupplier(e.ctx, e.admin, PurchaseReturnRequest{
		PurchaseID: p.ID, Reason: "remaining stock", RefundMethod: "credit",
		Lines: []domain.PurchaseReturnLine{{PurchaseItemID: item.ID, Quantity: 7}},
	})
	must(t, err)
	if second.RefundAmount != mustMoney("59.50") {
		t.Fatalf("final credit note = %s, want 59.50 (exact remainder)", second.RefundAmount)
	}
	got, err = e.app.GetPurchase(e.ctx, e.admin, p.ID)
	must(t, err)
	if got.ReturnedAmount != p.Total || got.Balance() != 0 {
		t.Fatalf("full return must credit exactly the invoice total: total=%s returned=%s balance=%s",
			got.Total, got.ReturnedAmount, got.Balance())
	}
	if e.batchQty(item.BatchID) != 0 {
		t.Fatalf("batch quantity after full return = %d, want 0", e.batchQty(item.BatchID))
	}
}

func TestCashDrawerReconciliation(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Drawer Med", "")
	e.stock(m, "D1", "2028-01-01", 10, "4", "10")

	session, err := e.app.OpenCashSession(e.ctx, e.cashier, mustMoney("100"), "morning shift")
	must(t, err)
	if session.ID == 0 || session.OpenedBy != e.cashierID {
		t.Fatalf("cash session not opened: %+v", session)
	}
	if _, err := e.app.OpenCashSession(e.ctx, e.cashier, mustMoney("50"), ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a second drawer must not open while one is active: %v", err)
	}

	e.sellOK([]CartLine{{m.ID, 2}}, "20") // 20 cash into the drawer
	if _, err := e.app.AddCashAdjustment(e.ctx, e.cashier, mustMoney("5"), "changed a note for coins"); err != nil {
		t.Fatalf("cash adjustment: %v", err)
	}
	if _, err := e.app.AddCashAdjustment(e.ctx, e.cashier, 0, "nothing"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("zero adjustment must be rejected: %v", err)
	}
	_, err = e.app.CreateExpense(e.ctx, e.admin, domain.Expense{
		Category: "Cleaning", Amount: mustMoney("10"), ExpenseDate: e.app.today(), PaymentMethod: domain.PayCash,
	})
	must(t, err)

	summary, err := e.app.CashSummaryForSession(e.ctx, e.cashier, session.ID)
	must(t, err)
	if summary.OpeningCash != mustMoney("100") || summary.CashSales != mustMoney("20") ||
		summary.CashExpenses != mustMoney("10") || summary.Adjustments != mustMoney("5") ||
		summary.ExpectedCash != mustMoney("115") {
		t.Fatalf("drawer summary wrong: %+v", summary)
	}

	closed, err := e.app.CloseCashSession(e.ctx, e.cashier, mustMoney("110"), "short by five")
	must(t, err)
	if closed.ExpectedCash != mustMoney("115") || closed.ClosingCash != mustMoney("110") ||
		closed.Difference != -mustMoney("5") || closed.ClosedByName != "cashier1" {
		t.Fatalf("closed drawer wrong: %+v", closed)
	}
	if _, err := e.app.CloseCashSession(e.ctx, e.cashier, mustMoney("0"), ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("closing with no open drawer must fail: %v", err)
	}
	if _, ok, err := e.app.CurrentCashSession(e.ctx, e.cashier); err != nil || ok {
		t.Fatalf("drawer should be closed: ok=%v err=%v", ok, err)
	}
}

func TestPharmacistRoleIsStoredAndEnforced(t *testing.T) {
	e := newEnv(t)
	u, err := e.app.CreateUser(e.ctx, e.admin, "pharm1", "Pharmacist One", "PharmPass123", domain.RolePharmacist)
	must(t, err)
	if u.Role != domain.RolePharmacist {
		t.Fatalf("created role = %s", u.Role)
	}
	// The old role column must stay inside its original CHECK constraint while
	// job_role carries the real role.
	var legacy, job string
	if err := e.app.db.QueryRow(`SELECT role, job_role FROM users WHERE id = ?`, u.ID).Scan(&legacy, &job); err != nil {
		t.Fatal(err)
	}
	if legacy != string(domain.RoleCashier) || job != string(domain.RolePharmacist) {
		t.Fatalf("legacy role=%q job_role=%q", legacy, job)
	}
	sess, err := e.app.Login(e.ctx, "pharm1", "PharmPass123")
	must(t, err)
	if sess.User.Role != domain.RolePharmacist {
		t.Fatalf("login returned role %s", sess.User.Role)
	}
	// Pharmacists manage customers but not expenses, users or settings.
	if _, err := e.app.CreateCustomer(e.ctx, sess.Token, domain.Customer{Name: "Pharmacy Customer"}); err != nil {
		t.Fatalf("pharmacist should manage customers: %v", err)
	}
	if _, err := e.app.CreateExpense(e.ctx, sess.Token, domain.Expense{
		Category: "Rent", Amount: mustMoney("1"), ExpenseDate: e.app.today(), PaymentMethod: domain.PayCash,
	}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("pharmacist must not manage expenses: %v", err)
	}
	if _, err := e.app.CreateUser(e.ctx, sess.Token, "someone", "Some One", "Someone123", domain.RoleCashier); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("pharmacist must not manage users: %v", err)
	}
	// Pharmacists can manage medicines (matching USER_GUIDE and admin screen).
	if _, err := e.app.CreateMedicine(e.ctx, sess.Token, domain.Medicine{Name: "PharmMed", DosageForm: "Tablet", StockUnit: "tablet"}); err != nil {
		t.Fatalf("pharmacist should manage medicines: %v", err)
	}
}

func TestTwoSameDayCashShiftsDoNotDoubleCount(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("ShiftMed", "")
	e.stock(m, "SM1", "2028-01-01", 20, "4", "10")

	s1, err := e.app.OpenCashSession(e.ctx, e.cashier, mustMoney("50"), "morning")
	must(t, err)
	e.sellOK([]CartLine{{m.ID, 1}}, "10") // +10 cash
	exp, err := e.app.CreateExpense(e.ctx, e.admin, domain.Expense{
		Category: "Tea", Amount: mustMoney("5"), ExpenseDate: e.app.today(), PaymentMethod: domain.PayCash,
	})
	must(t, err)
	_, err = e.app.AddCashAdjustment(e.ctx, e.cashier, -mustMoney("2"), "paid out coins")
	must(t, err)
	c1, err := e.app.CloseCashSession(e.ctx, e.cashier, mustMoney("53"), "ok")
	must(t, err)
	if c1.ExpectedCash != mustMoney("53") || c1.Difference != 0 {
		t.Fatalf("shift 1 expected=53 diff=0, got expected=%s diff=%s", c1.ExpectedCash, c1.Difference)
	}
	// Expenses linked to a closed shift cannot be edited or deleted.
	exp.Amount = mustMoney("99")
	if _, err := e.app.UpdateExpense(e.ctx, e.admin, exp); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("editing expense in closed shift must fail: %v", err)
	}
	if err := e.app.DeleteExpense(e.ctx, e.admin, exp.ID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("deleting expense in closed shift must fail: %v", err)
	}

	// Open shift 2 immediately (same second, same day): neither shift 1's sale nor its expense may appear.
	s2, err := e.app.OpenCashSession(e.ctx, e.cashier, mustMoney("20"), "afternoon")
	must(t, err)
	if s2.ID == s1.ID {
		t.Fatal("expected distinct session ids")
	}
	e.sellOK([]CartLine{{m.ID, 2}}, "20") // +20 cash
	sum2, err := e.app.CashSummaryForSession(e.ctx, e.cashier, s2.ID)
	must(t, err)
	if sum2.CashSales != mustMoney("20") || sum2.CashExpenses != 0 || sum2.Adjustments != 0 || sum2.ExpectedCash != mustMoney("40") {
		t.Fatalf("shift 2 leaked shift 1 activity: %+v", sum2)
	}
}

func TestRegressionGuards(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("GuardMed", "")
	e.stock(m, "GM1", "2028-01-01", 20, "5", "10")

	// Cashiers cannot create customers or modify credit limits.
	if _, err := e.app.CreateCustomer(e.ctx, e.cashier, domain.Customer{Name: "No", CreditLimit: mustMoney("500")}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier must not create customers: %v", err)
	}
	// SeedDemoData is forbidden when Demo option is false.
	if err := e.app.SeedDemoData(e.ctx, e.admin); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("SeedDemoData must be blocked outside --demo: %v", err)
	}
	// UpdateCustomer cannot archive a customer who still owes money.
	c, err := e.app.CreateCustomer(e.ctx, e.admin, domain.Customer{Name: "Debtor", CreditLimit: mustMoney("100")})
	must(t, err)
	_, err = e.creditSale(c.ID, []CartLine{{m.ID, 2}})
	must(t, err)
	c.Active = false
	if _, err := e.app.UpdateCustomer(e.ctx, e.admin, c); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("archiving debtor via UpdateCustomer must fail: %v", err)
	}
	// Cancelling a received purchase that has payments recorded must fail.
	var pid int64
	must(t, e.app.db.QueryRow(`SELECT purchase_id FROM batches WHERE medicine_id = ? LIMIT 1`, m.ID).Scan(&pid))
	must(t, e.app.RecordSupplierPayment(e.ctx, e.admin, pid, mustMoney("10")))
	if err := e.app.CancelPurchase(e.ctx, e.admin, pid, "mistake"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("cancelling a paid purchase must fail: %v", err)
	}
	// Split-payment returns require explicit refund method.
	e.subSeq++
	splitRes, err := e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
		SubmissionID: "split-ret-guard",
		Lines:        []CartLine{{m.ID, 2}}, // total 20
		Payments: []PaymentRequest{
			{Method: domain.PayCash, Amount: mustMoney("5"), Tendered: mustMoney("5")},
			{Method: domain.PayCard, Amount: mustMoney("15"), Tendered: mustMoney("15")},
		},
	})
	must(t, err)
	if _, err := e.app.CancelSale(e.ctx, e.admin, splitRes.Sale.ID, "changed mind"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("split-payment cancel without explicit method must fail: %v", err)
	}
	if _, err := e.app.CancelSaleWithMethod(e.ctx, e.admin, splitRes.Sale.ID, "changed mind", domain.PayCard); err != nil {
		t.Fatalf("split-payment cancel with explicit method failed: %v", err)
	}
	// Fast POS search returns FEFO price in bulk without N+1 calls.
	results, err := e.app.SearchMedicinesForPOS(e.ctx, e.cashier, "GuardMed", 10)
	must(t, err)
	if len(results) != 1 || !results[0].HasPrice || results[0].UnitPrice != mustMoney("10") {
		t.Fatalf("SearchMedicinesForPOS wrong: %+v", results)
	}
}

func TestPasswordResetRevokesSessionsAndClearsLockout(t *testing.T) {
	e := newEnv(t)
	s, err := e.app.Login(e.ctx, "cashier1", "Cashier123")
	must(t, err)
	// Lock the account.
	for i := 0; i < maxLoginFailures; i++ {
		_, _ = e.app.Login(e.ctx, "cashier1", "wrong-pass-1")
	}
	// Admin resets password -> existing session revoked and lockout cleared.
	must(t, e.app.ResetPassword(e.ctx, e.admin, e.cashierID, "ResetPass123"))
	if _, err := e.app.ListMedicines(e.ctx, s.Token, "", false); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Fatalf("old session must be revoked after password reset: %v", err)
	}
	if _, err := e.app.Login(e.ctx, "cashier1", "ResetPass123"); err != nil {
		t.Fatalf("reset password should clear lockout immediately: %v", err)
	}
}
