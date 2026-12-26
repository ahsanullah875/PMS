package application

import (
	"errors"
	"fmt"
	"testing"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

func saleItemIDs(s domain.Sale) []int64 {
	var ids []int64
	for _, it := range s.Items {
		ids = append(ids, it.ID)
	}
	return ids
}

func TestReturnFlowQuarantinesStockAndLimitsQuantities(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Returnable", "")
	b := e.stock(m, "R1", "2027-12-31", 100, "6.00", "10.00")
	sale := e.sellOK([]CartLine{{m.ID, 10}}, "100") // Rs 100.00
	item := sale.Items[0].ID

	// Returns need the permission and a reason.
	if _, err := e.app.ProcessReturn(e.ctx, e.cashier, ReturnRequest{SaleID: sale.ID, Reason: "x", Lines: []ReturnLine{{item, 1}}}); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier must not process returns: %v", err)
	}
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: " ", Lines: []ReturnLine{{item, 1}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reason is required: %v", err)
	}

	ret, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "wrong medicine", Lines: []ReturnLine{{item, 4}}})
	must(t, err)
	if ret.RefundAmount != mustMoney("40") {
		t.Fatalf("refund = %s, want 40.00", ret.RefundAmount)
	}
	got, _ := e.app.GetSale(e.ctx, e.admin, sale.ID)
	if got.Status != domain.SalePartiallyReturned || got.Items[0].ReturnedQuantity != 4 {
		t.Fatalf("sale state wrong: %s returned=%d", got.Status, got.Items[0].ReturnedQuantity)
	}

	// The 4 returned units are in a NEW quarantine batch and are not sellable.
	qid := ret.Items[0].QuarantineBatchID
	var status string
	var qty int64
	must(t, e.app.db.QueryRow(`SELECT status, quantity FROM batches WHERE id = ?`, qid).Scan(&status, &qty))
	if status != string(domain.BatchQuarantine) || qty != 4 {
		t.Fatalf("quarantine batch wrong: %s x%d", status, qty)
	}
	if e.batchQty(b) != 90 {
		t.Fatalf("original batch must NOT regain stock automatically: %d", e.batchQty(b))
	}
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	if stock[0].SellableQty != 90 || stock[0].QuarantineQty != 4 {
		t.Fatalf("stock split wrong: %+v", stock[0])
	}
	if n := e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind='return_quarantine' AND quantity_delta = 4`); n != 1 {
		t.Fatal("return movement missing")
	}
	// The sale is NOT deleted and the original rows are intact.
	if e.count(`SELECT COUNT(*) FROM sales`) != 1 || e.count(`SELECT COUNT(*) FROM sale_items`) != 1 {
		t.Fatal("a return must not delete the sale")
	}

	// Cannot return more than remains (6 left).
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "again", Lines: []ReturnLine{{item, 7}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("over-return must be rejected: %v", err)
	}
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "again", Lines: []ReturnLine{{item, 4}, {item, 3}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("split lines cannot exceed the limit either: %v", err)
	}
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "neg", Lines: []ReturnLine{{item, -1}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("negative return quantity must be rejected: %v", err)
	}
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "foreign", Lines: []ReturnLine{{99999, 1}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("an item from another sale must be rejected: %v", err)
	}

	ret2, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "rest", Lines: []ReturnLine{{item, 6}}})
	must(t, err)
	if ret.RefundAmount+ret2.RefundAmount != sale.Total {
		t.Fatalf("refunds %s + %s != sale total %s", ret.RefundAmount, ret2.RefundAmount, sale.Total)
	}
	got, _ = e.app.GetSale(e.ctx, e.admin, sale.ID)
	if got.Status != domain.SaleReturned {
		t.Fatalf("status = %s, want returned", got.Status)
	}
	if _, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "more", Lines: []ReturnLine{{item, 1}}}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a fully returned sale accepts no more returns: %v", err)
	}
	if e.count(`SELECT SUM(refund_amount) FROM returns`) != int64(sale.Total) {
		t.Fatal("total refunded must equal the sale total, never more")
	}
}

func TestRefundsNeverCreateMoneyWithDiscountAndTax(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Awkward", "")
	e.stock(m, "W", "2027-12-31", 100, "10.00", "33.33")
	settings, _ := e.app.GetSettings(e.ctx, e.admin)
	settings.TaxEnabled, settings.TaxName, settings.TaxRateBP = true, "GST", 1700
	must(t, e.app.SaveSettings(e.ctx, e.admin, settings))

	e.subSeq++
	r, err := e.app.CompleteSale(e.ctx, e.admin, CompleteSaleRequest{SubmissionID: fmt.Sprintf("w-%d", e.subSeq),
		Lines: []CartLine{{m.ID, 3}}, Discount: mustMoney("10.00"), Method: domain.PayCash, Tendered: mustMoney("500")})
	must(t, err)
	sale := r.Sale // 3 x 33.33 = 99.99 - 10.00 = 89.99, tax 15.30 (17% of 89.99 = 15.2983), total 105.29
	item := sale.Items[0].ID

	var refunded money.Money
	for i := 0; i < 3; i++ {
		ret, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "one by one", Lines: []ReturnLine{{item, 1}}})
		must(t, err)
		if ret.RefundAmount <= 0 {
			t.Fatalf("refund %d is %s", i+1, ret.RefundAmount)
		}
		refunded += ret.RefundAmount
		if refunded > sale.Total {
			t.Fatalf("refunded %s exceeds what the customer paid %s", refunded, sale.Total)
		}
	}
	if refunded != sale.Total {
		t.Fatalf("after returning everything the refunds must equal the total exactly: %s vs %s", refunded, sale.Total)
	}
	var net int64
	e.app.db.QueryRow(`SELECT SUM(refund_net_amount) FROM returns`).Scan(&net)
	if money.Money(net) != sale.Subtotal-sale.Discount {
		t.Fatalf("net refunds %d != net sale %s", net, sale.Subtotal-sale.Discount)
	}
}

func TestCancelSale(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Cancellable", "")
	e.stock(m, "K", "2027-12-31", 50, "2", "5")
	e.stock(m, "K2", "2028-12-31", 50, "2", "6")
	sale := e.sellOK([]CartLine{{m.ID, 60}}, "1000") // spans both batches

	if _, err := e.app.CancelSale(e.ctx, e.cashier, sale.ID, "customer left"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier must not cancel sales: %v", err)
	}
	if _, err := e.app.CancelSale(e.ctx, e.admin, sale.ID, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a reason is required: %v", err)
	}
	ret, err := e.app.CancelSale(e.ctx, e.admin, sale.ID, "customer changed their mind")
	must(t, err)
	if ret.Kind != "cancellation" || ret.RefundAmount != sale.Total || len(ret.Items) != 2 {
		t.Fatalf("cancellation wrong: %+v", ret)
	}
	got, _ := e.app.GetSale(e.ctx, e.admin, sale.ID)
	if got.Status != domain.SaleCancelled {
		t.Fatalf("status = %s", got.Status)
	}
	// Cancelling twice must not refund twice.
	if _, err := e.app.CancelSale(e.ctx, e.admin, sale.ID, "again"); err == nil {
		t.Fatal("a cancelled sale cannot be cancelled again")
	}
	if e.count(`SELECT COUNT(*) FROM returns`) != 1 {
		t.Fatal("second cancellation created a return")
	}
	// Cancelled stock is quarantined, not silently back on the shelf.
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	if stock[0].SellableQty != 40 || stock[0].QuarantineQty != 60 {
		t.Fatalf("stock after cancel: %+v", stock[0])
	}
	// A partially returned sale cannot be "cancelled" (use returns instead).
	s2 := e.sellOK([]CartLine{{m.ID, 4}}, "100")
	_, err = e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: s2.ID, Reason: "one", Lines: []ReturnLine{{s2.Items[0].ID, 1}}})
	must(t, err)
	if _, err := e.app.CancelSale(e.ctx, e.admin, s2.ID, "all"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("partially returned sale cannot be cancelled: %v", err)
	}
}

func TestRestockApprovalRules(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Inspect", "")
	e.stock(m, "I1", "2027-03-01", 20, "2", "5")
	sale := e.sellOK([]CartLine{{m.ID, 5}}, "100")
	ret, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "packaging damaged", Lines: []ReturnLine{{sale.Items[0].ID, 5}}})
	must(t, err)
	qid := ret.Items[0].QuarantineBatchID

	if err := e.app.ApproveRestock(e.ctx, e.cashier, qid, "looks fine"); !errors.Is(err, domain.ErrForbidden) {
		t.Fatalf("cashier must not release quarantine: %v", err)
	}
	if err := e.app.ApproveRestock(e.ctx, e.admin, qid, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("an inspection note is required: %v", err)
	}
	must(t, e.app.ApproveRestock(e.ctx, e.admin, qid, "seals intact, stored cold"))
	if err := e.app.ApproveRestock(e.ctx, e.admin, qid, "again"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("only quarantined batches can be released: %v", err)
	}
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	if stock[0].SellableQty != 20 || stock[0].QuarantineQty != 0 {
		t.Fatalf("released stock should be sellable again: %+v", stock[0])
	}

	// Expired returned stock can never be released.
	sale2 := e.sellOK([]CartLine{{m.ID, 2}}, "100")
	ret2, _ := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale2.ID, Reason: "returned", Lines: []ReturnLine{{sale2.Items[0].ID, 2}}})
	e.jump(date("2027-03-02"))
	if err := e.app.ApproveRestock(e.ctx, e.admin, ret2.Items[0].QuarantineBatchID, "checked"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expired stock must not be released: %v", err)
	}
}

func TestReturnRollsBackOnFailure(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Atomic", "")
	b := e.stock(m, "A1", "2027-12-31", 30, "2", "5")
	e.stock(m, "A2", "2028-12-31", 30, "2", "5")
	sale := e.sellOK([]CartLine{{m.ID, 40}}, "1000") // two sale items

	calls := 0
	e.app.failAt = func(step string) error {
		if step == "after_return_item" {
			calls++
			if calls == 2 {
				return errors.New("simulated failure")
			}
		}
		return nil
	}
	_, err := e.app.ProcessReturn(e.ctx, e.admin, ReturnRequest{SaleID: sale.ID, Reason: "fail me",
		Lines: []ReturnLine{{sale.Items[0].ID, 30}, {sale.Items[1].ID, 10}}})
	if err == nil {
		t.Fatal("expected the simulated failure")
	}
	e.app.failAt = nil
	if e.count(`SELECT COUNT(*) FROM returns`) != 0 || e.count(`SELECT COUNT(*) FROM batches WHERE status='quarantine'`) != 0 {
		t.Fatal("return rows or quarantine batches survived the rollback")
	}
	if e.count(`SELECT SUM(returned_quantity) FROM sale_items`) != 0 {
		t.Fatal("returned quantities survived the rollback")
	}
	got, _ := e.app.GetSale(e.ctx, e.admin, sale.ID)
	if got.Status != domain.SaleCompleted {
		t.Fatalf("sale status changed to %s", got.Status)
	}
	_ = b
}
