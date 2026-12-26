package application

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"pharmacy-pos/internal/domain"
)

func TestSaleUsesFEFOAndCalculatesTotals(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Panadol", "")
	late := e.stock(m, "LATE", "2028-01-01", 50, "1.00", "2.00")
	soon := e.stock(m, "SOON", "2027-01-01", 10, "0.90", "1.80")

	sale := e.sellOK([]CartLine{{m.ID, 25}}, "100")
	// 10 x 1.80 from the soonest batch + 15 x 2.00 from the next = 18 + 30
	if sale.Subtotal != mustMoney("48") || sale.Total != mustMoney("48") {
		t.Fatalf("totals wrong: subtotal=%s total=%s", sale.Subtotal, sale.Total)
	}
	if len(sale.Items) != 2 || sale.Items[0].BatchID != soon || sale.Items[0].Quantity != 10 ||
		sale.Items[1].BatchID != late || sale.Items[1].Quantity != 15 {
		t.Fatalf("FEFO allocation wrong: %+v", sale.Items)
	}
	if sale.Items[0].LineTotal != mustMoney("18") || sale.Items[1].LineTotal != mustMoney("30") {
		t.Fatalf("line totals wrong: %+v", sale.Items)
	}
	if sale.Payment.Tendered != mustMoney("100") || sale.Payment.Change != mustMoney("52") {
		t.Fatalf("payment wrong: %+v", sale.Payment)
	}
	if e.batchQty(soon) != 0 || e.batchQty(late) != 35 {
		t.Fatalf("stock wrong: soon=%d late=%d", e.batchQty(soon), e.batchQty(late))
	}
	if !strings.HasPrefix(sale.ReceiptNumber, "RCT-") {
		t.Fatalf("receipt number: %q", sale.ReceiptNumber)
	}
	// Every unit sold has a movement with the user and the receipt.
	if n := e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind='sale' AND quantity_delta < 0 AND user_id = ?`, e.cashierID); n != 2 {
		t.Fatalf("expected 2 sale movements, got %d", n)
	}
	var movedTotal int64
	e.app.db.QueryRow(`SELECT -SUM(quantity_delta) FROM stock_movements WHERE kind='sale'`).Scan(&movedTotal)
	if movedTotal != 25 {
		t.Fatalf("movements deduct %d units, want 25", movedTotal)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_logs WHERE action='sale.completed' AND entity_id = ?`, sale.ID); n != 1 {
		t.Fatalf("sale audit record missing")
	}
}

func TestReceiptNumbersAreUniqueAndSequential(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Seq", "")
	e.stock(m, "S", "2027-12-31", 100, "1", "2")
	seen := map[string]bool{}
	for i := 0; i < 5; i++ {
		s := e.sellOK([]CartLine{{m.ID, 1}}, "10")
		if seen[s.ReceiptNumber] {
			t.Fatalf("duplicate receipt number %s", s.ReceiptNumber)
		}
		seen[s.ReceiptNumber] = true
	}
	if !seen["RCT-000001"] || !seen["RCT-000005"] {
		t.Fatalf("receipt numbers not sequential: %v", seen)
	}
}

func TestExpiredAndRecalledBatchesAreNeverSold(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Fragile", "")
	good := e.stock(m, "GOOD", "2028-01-01", 5, "1", "2")
	expiring := e.stock(m, "EXP", "2026-12-01", 100, "1", "2")
	recalled := e.stock(m, "BAD", "2027-01-01", 100, "1", "2")
	must(t, e.app.RecallBatch(e.ctx, e.admin, recalled, "manufacturer recall"))

	// Today the soonest-expiring valid batch is used first (FEFO); recalled stock is ignored.
	e.sellOK([]CartLine{{m.ID, 3}}, "100")
	if e.batchQty(expiring) != 97 || e.batchQty(recalled) != 100 {
		t.Fatalf("expiring=%d recalled=%d", e.batchQty(expiring), e.batchQty(recalled))
	}

	// Time passes: the first batch is now past its expiry date.
	e.jump(date("2026-12-02"))
	e.sellOK([]CartLine{{m.ID, 5}}, "100") // can only come from the good batch
	if e.batchQty(good) != 0 || e.batchQty(expiring) != 97 {
		t.Fatalf("good=%d expiring=%d; expired stock must not be sold", e.batchQty(good), e.batchQty(expiring))
	}
	// 197 units are physically on hand but none is sellable.
	_, err := e.sell(e.cashier, []CartLine{{m.ID, 1}}, domain.PayCash, "100")
	if !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("expired and recalled stock must not satisfy a sale: %v", err)
	}
	// Selling on the exact expiry date is still allowed.
	e.jump(date("2028-01-01"))
	e.stock(m, "LASTDAY", "2028-01-01", 2, "1", "2")
	e.sellOK([]CartLine{{m.ID, 2}}, "100")
}

func TestOversellingIsRejected(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Scarce", "")
	b := e.stock(m, "S1", "2027-12-31", 5, "1", "2")
	_, err := e.sell(e.cashier, []CartLine{{m.ID, 6}}, domain.PayCash, "100")
	if !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("expected insufficient stock, got %v", err)
	}
	if !strings.Contains(err.Error(), "Scarce") {
		t.Errorf("error should name the medicine: %v", err)
	}
	if e.batchQty(b) != 5 || e.count(`SELECT COUNT(*) FROM sales`) != 0 {
		t.Fatal("a refused sale must change nothing")
	}
	// Splitting the same medicine over two cart lines cannot bypass the check.
	_, err = e.sell(e.cashier, []CartLine{{m.ID, 3}, {m.ID, 3}}, domain.PayCash, "100")
	if !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("duplicate cart lines must be merged before checking stock: %v", err)
	}
	// Exactly the available quantity works and leaves zero, never negative.
	e.sellOK([]CartLine{{m.ID, 5}}, "100")
	if e.batchQty(b) != 0 {
		t.Fatalf("stock = %d, want 0", e.batchQty(b))
	}
}

func TestInvalidCartInputs(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Input", "")
	e.stock(m, "I", "2027-12-31", 10, "1", "2")
	cases := map[string][]CartLine{
		"empty cart":        {},
		"zero quantity":     {{m.ID, 0}},
		"negative quantity": {{m.ID, -2}},
		"unknown medicine":  {{9999, 1}},
	}
	for name, lines := range cases {
		if _, err := e.sell(e.cashier, lines, domain.PayCash, "100"); err == nil {
			t.Errorf("%s should be rejected", name)
		}
	}
	if e.count(`SELECT COUNT(*) FROM sales`) != 0 {
		t.Fatal("invalid carts must not create sales")
	}
}

func TestPaymentValidation(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Payable", "")
	b := e.stock(m, "P", "2027-12-31", 10, "5", "10") // 2 units = Rs 20

	if _, err := e.sell(e.cashier, []CartLine{{m.ID, 2}}, domain.PayCash, "19.99"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("cash below total must be rejected: %v", err)
	}
	if _, err := e.sell(e.cashier, []CartLine{{m.ID, 2}}, domain.PayCard, "25"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("card amount different from total must be rejected: %v", err)
	}
	if _, err := e.sell(e.cashier, []CartLine{{m.ID, 2}}, "crypto", "20"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("unknown method must be rejected: %v", err)
	}
	if e.batchQty(b) != 10 || e.count(`SELECT COUNT(*) FROM sales`) != 0 {
		t.Fatal("rejected payments must not change stock or create sales")
	}
	r, err := e.sell(e.cashier, []CartLine{{m.ID, 2}}, domain.PayCard, "20")
	must(t, err)
	if r.Sale.Payment.Method != domain.PayCard || r.Sale.Payment.Change != 0 {
		t.Fatalf("card sale wrong: %+v", r.Sale.Payment)
	}
	r, err = e.sell(e.cashier, []CartLine{{m.ID, 1}}, domain.PayCash, "50")
	must(t, err)
	if r.Sale.Payment.Change != mustMoney("40") {
		t.Fatalf("change = %s, want 40.00", r.Sale.Payment.Change)
	}
}

func TestDiscountAuthorizationAndTax(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Taxed", "")
	e.stock(m, "T", "2027-12-31", 100, "50", "100")

	settings, _ := e.app.GetSettings(e.ctx, e.admin)
	settings.TaxEnabled, settings.TaxName, settings.TaxRateBP = true, "GST", 1700
	must(t, e.app.SaveSettings(e.ctx, e.admin, settings))

	req := func(discount string) CompleteSaleRequest {
		e.subSeq++
		return CompleteSaleRequest{SubmissionID: fmt.Sprintf("d-%d", e.subSeq), Lines: []CartLine{{m.ID, 3}},
			Discount: mustMoney(discount), Method: domain.PayCash, Tendered: mustMoney("1000")}
	}
	// Cashier limit is 5% of Rs 300 = Rs 15.
	if _, err := e.app.CompleteSale(e.ctx, e.cashier, req("15.01")); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("discount above the cashier limit must be forbidden: %v", err)
	}
	r, err := e.app.CompleteSale(e.ctx, e.cashier, req("15"))
	must(t, err)
	// subtotal 300 - 15 = 285; 17% tax = 48.45; total 333.45; change 666.55
	s := r.Sale
	if s.Subtotal != mustMoney("300") || s.Discount != mustMoney("15") || s.Tax != mustMoney("48.45") ||
		s.Total != mustMoney("333.45") || s.Payment.Change != mustMoney("666.55") {
		t.Fatalf("totals wrong: %+v", s)
	}
	// An admin may exceed the cashier limit but never the subtotal.
	if _, err := e.app.CompleteSale(e.ctx, e.admin, req("150")); err != nil {
		t.Fatalf("admin discount should be allowed: %v", err)
	}
	if _, err := e.app.CompleteSale(e.ctx, e.admin, req("300.01")); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("discount above the subtotal must be rejected: %v", err)
	}
	neg := req("0")
	neg.Discount = -5
	if _, err := e.app.CompleteSale(e.ctx, e.admin, neg); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("negative discount must be rejected: %v", err)
	}
}

func TestPreviewMatchesCompletedSale(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Preview", "")
	e.stock(m, "A", "2027-01-01", 5, "1", "3")
	e.stock(m, "B", "2028-01-01", 50, "1", "4")
	lines := []CartLine{{m.ID, 12}}
	pre, err := e.app.PreviewSale(e.ctx, e.cashier, lines, 0)
	must(t, err)
	sale := e.sellOK(lines, "500")
	if pre.Totals.Total != sale.Total || pre.Totals.Subtotal != sale.Subtotal {
		t.Fatalf("preview %+v differs from sale %+v", pre, sale)
	}
	if e.count(`SELECT COUNT(*) FROM sales`) != 1 {
		t.Fatal("preview must not save anything")
	}
}

func TestDuplicateSubmissionDeductsStockOnce(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Double", "")
	b := e.stock(m, "D", "2027-12-31", 10, "1", "2")
	req := CompleteSaleRequest{SubmissionID: "same-checkout", Lines: []CartLine{{m.ID, 4}}, Method: domain.PayCash, Tendered: mustMoney("100")}

	first, err := e.app.CompleteSale(e.ctx, e.cashier, req)
	must(t, err)
	second, err := e.app.CompleteSale(e.ctx, e.cashier, req) // the cashier clicked twice
	must(t, err)
	if first.Duplicate || !second.Duplicate {
		t.Fatalf("duplicate flags wrong: first=%v second=%v", first.Duplicate, second.Duplicate)
	}
	if first.Sale.ID != second.Sale.ID || first.Sale.ReceiptNumber != second.Sale.ReceiptNumber {
		t.Fatal("the duplicate must return the original sale")
	}
	if e.batchQty(b) != 6 || e.count(`SELECT COUNT(*) FROM sales`) != 1 {
		t.Fatalf("stock=%d sales=%d; a sale must deduct exactly once", e.batchQty(b), e.count(`SELECT COUNT(*) FROM sales`))
	}
	if e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind='sale'`) != 1 {
		t.Fatal("duplicate submission created extra movements")
	}
}

func TestDuplicateSubmissionCannotReuseAnotherCashiersSale(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Double", "")
	b := e.stock(m, "D", "2027-12-31", 10, "1", "2")
	req := CompleteSaleRequest{SubmissionID: "shared-checkout", Lines: []CartLine{{m.ID, 4}}, Method: domain.PayCash, Tendered: mustMoney("100")}

	first, err := e.app.CompleteSale(e.ctx, e.cashier, req)
	must(t, err)
	if first.Sale.CashierID != e.cashierID {
		t.Fatalf("first sale cashier = %d, want %d", first.Sale.CashierID, e.cashierID)
	}

	_, err = e.app.CompleteSale(e.ctx, e.admin, req)
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("another user reusing the submission id must be rejected, got %v", err)
	}
	if first.Sale.ID == 0 || e.batchQty(b) != 6 || e.count(`SELECT COUNT(*) FROM sales`) != 1 {
		t.Fatalf("rejected reuse changed stock or sales: qty=%d sales=%d", e.batchQty(b), e.count(`SELECT COUNT(*) FROM sales`))
	}
}

func TestFailedSaleRollsBackEverything(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Rollback", "")
	a := e.stock(m, "A", "2027-01-01", 5, "1", "2")
	b := e.stock(m, "B", "2028-01-01", 50, "1", "2")

	calls := 0
	e.app.failAt = func(step string) error {
		if step == "after_deduct_item" {
			calls++
			if calls == 2 { // the first batch has been fully deducted; now fail
				return errors.New("simulated database failure")
			}
		}
		return nil
	}
	_, err := e.sell(e.cashier, []CartLine{{m.ID, 20}}, domain.PayCash, "100")
	if err == nil {
		t.Fatal("expected the simulated failure")
	}
	e.app.failAt = nil

	if e.batchQty(a) != 5 || e.batchQty(b) != 50 {
		t.Fatalf("stock not rolled back: a=%d b=%d", e.batchQty(a), e.batchQty(b))
	}
	for _, table := range []string{"sales", "sale_items", "payments"} {
		if n := e.count(`SELECT COUNT(*) FROM ` + table); n != 0 {
			t.Errorf("%s has %d rows after rollback", table, n)
		}
	}
	if n := e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind='sale'`); n != 0 {
		t.Errorf("%d sale movements remain after rollback", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_logs WHERE action='sale.completed'`); n != 0 {
		t.Errorf("audit record for a failed sale was kept")
	}
	// The receipt number consumed inside the rolled-back transaction is reusable.
	s := e.sellOK([]CartLine{{m.ID, 20}}, "100")
	if s.ReceiptNumber != "RCT-000001" {
		t.Fatalf("receipt counter should have rolled back too, got %s", s.ReceiptNumber)
	}
}

func TestConcurrentSalesCannotOversell(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Contended", "")
	b := e.stock(m, "C1", "2027-12-31", 5, "1", "2")

	const attempts = 12
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded, insufficient := 0, 0
	var other []error
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := e.app.CompleteSale(e.ctx, e.cashier, CompleteSaleRequest{
				SubmissionID: fmt.Sprintf("race-%d", i), Lines: []CartLine{{m.ID, 1}}, Method: domain.PayCash, Tendered: mustMoney("10")})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				succeeded++
			case errors.Is(err, domain.ErrInsufficientStock):
				insufficient++
			default:
				other = append(other, err)
			}
		}(i)
	}
	wg.Wait()
	if len(other) > 0 {
		t.Fatalf("unexpected errors: %v", other)
	}
	if succeeded != 5 || insufficient != attempts-5 {
		t.Fatalf("succeeded=%d insufficient=%d; exactly 5 sales may succeed", succeeded, insufficient)
	}
	if e.batchQty(b) != 0 || e.count(`SELECT COUNT(*) FROM sales`) != 5 {
		t.Fatalf("stock=%d sales=%d", e.batchQty(b), e.count(`SELECT COUNT(*) FROM sales`))
	}
	if n := e.count(`SELECT COUNT(DISTINCT receipt_number) FROM sales`); n != 5 {
		t.Fatalf("receipt numbers not unique under concurrency: %d", n)
	}
}

func TestGroupedSaleLinesAndReceipt(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Receipted Medicine With A Rather Long Name 500mg", "")
	e.stock(m, "A", "2027-01-01", 5, "1", "3")
	e.stock(m, "B", "2028-01-01", 50, "1", "4")
	sale := e.sellOK([]CartLine{{m.ID, 8}}, "100") // 5@3 + 3@4 = 27
	lines := GroupSaleLines(sale.Items)
	if len(lines) != 1 || lines[0].Quantity != 8 || lines[0].LineTotal != mustMoney("27") {
		t.Fatalf("grouping wrong: %+v", lines)
	}
	text, err := e.app.ReceiptText(e.ctx, e.cashier, sale.ID)
	must(t, err)
	for _, want := range []string{sale.ReceiptNumber, "My Pharmacy", "27.00", "73.00", "cashier1", "5 x 3.00", "3 x 4.00"} {
		if !strings.Contains(text, want) {
			t.Errorf("receipt is missing %q:\n%s", want, text)
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if len([]rune(l)) > 40 {
			t.Errorf("receipt line longer than 40 columns: %q", l)
		}
	}
	path, err := e.app.SaveReceiptFile(e.ctx, e.cashier, sale.ID)
	must(t, err)
	if !strings.HasSuffix(path, sale.ReceiptNumber+".txt") {
		t.Fatalf("receipt file path: %s", path)
	}
}
