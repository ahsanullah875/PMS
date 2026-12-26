package application

import (
	"errors"
	"testing"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

func TestMedicineLifecycle(t *testing.T) {
	e := newEnv(t)

	m := e.medicine("Panadol 500mg", "1001")
	if m.ID == 0 || !m.Active {
		t.Fatalf("medicine not saved properly: %+v", m)
	}

	// Required fields.
	_, err := e.app.CreateMedicine(e.ctx, e.admin, domain.Medicine{Name: "  ", DosageForm: "Tablet", StockUnit: "tablet"})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("blank name must fail validation, got %v", err)
	}
	_, err = e.app.CreateMedicine(e.ctx, e.admin, domain.Medicine{Name: "X", DosageForm: "Tablet"})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("missing stock unit must fail validation, got %v", err)
	}

	// Duplicate active barcode.
	_, err = e.app.CreateMedicine(e.ctx, e.admin, domain.Medicine{Name: "Other", DosageForm: "Tablet", StockUnit: "tablet", Barcode: "1001"})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("duplicate barcode must be rejected, got %v", err)
	}

	// Edit.
	m.Strength = "500 mg"
	m.Brand = "GSK"
	must(t, e.app.UpdateMedicine(e.ctx, e.admin, m))
	got, err := e.app.GetMedicine(e.ctx, e.admin, m.ID)
	must(t, err)
	if got.Strength != "500 mg" || got.Brand != "GSK" {
		t.Fatalf("update not saved: %+v", got)
	}

	// Editing into another medicine's barcode is rejected.
	m2 := e.medicine("Brufen", "2002")
	m2.Barcode = "1001"
	if err := e.app.UpdateMedicine(e.ctx, e.admin, m2); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("barcode clash on update must fail, got %v", err)
	}

	// Search by name, generic name, brand and barcode.
	m3, err := e.app.CreateMedicine(e.ctx, e.admin, domain.Medicine{Name: "Calpol", GenericName: "Paracetamol", Brand: "Haleon",
		DosageForm: "Syrup", StockUnit: "bottle", Barcode: "3003"})
	must(t, err)
	for term, want := range map[string]int64{"calp": m3.ID, "paraceta": m3.ID, "haleon": m3.ID, "3003": m3.ID, "bruf": m2.ID} {
		res, err := e.app.ListMedicines(e.ctx, e.cashier, term, false)
		must(t, err)
		if len(res) != 1 || res[0].ID != want {
			t.Errorf("search %q returned %d results (first: %v)", term, len(res), res)
		}
	}
	// LIKE wildcards typed by the user are treated literally.
	if res, _ := e.app.ListMedicines(e.ctx, e.cashier, "%", false); len(res) != 0 {
		t.Errorf("a literal %% must not match everything, got %d", len(res))
	}

	// Archive keeps the record, hides it from normal lists and frees the barcode.
	must(t, e.app.ArchiveMedicine(e.ctx, e.admin, m.ID))
	active, _ := e.app.ListMedicines(e.ctx, e.admin, "Panadol", false)
	all, _ := e.app.ListMedicines(e.ctx, e.admin, "Panadol", true)
	if len(active) != 0 || len(all) != 1 || all[0].Active {
		t.Fatalf("archive behaviour wrong: active=%d all=%d", len(active), len(all))
	}
	if _, err := e.app.FindByBarcode(e.ctx, e.cashier, "1001"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("archived medicine must not be found by barcode, got %v", err)
	}
	newOwner := e.medicine("Panadol Extra", "1001") // barcode is free again
	if err := e.app.RestoreMedicine(e.ctx, e.admin, m.ID); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("restoring into a taken barcode must fail, got %v", err)
	}
	must(t, e.app.ArchiveMedicine(e.ctx, e.admin, newOwner.ID))
	must(t, e.app.RestoreMedicine(e.ctx, e.admin, m.ID))
}

func TestArchivedMedicineKeepsHistoryAndCannotBeSold(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Augmentin", "")
	e.stock(m, "B1", "2027-12-31", 20, "5.00", "8.00")
	sale := e.sellOK([]CartLine{{m.ID, 2}}, "100")

	must(t, e.app.ArchiveMedicine(e.ctx, e.admin, m.ID))

	if _, err := e.sell(e.cashier, []CartLine{{m.ID, 1}}, domain.PayCash, "100"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("archived medicine must not be sellable, got %v", err)
	}
	// The old sale is still intact and readable, with the medicine's name.
	got, err := e.app.GetSale(e.ctx, e.cashier, sale.ID)
	must(t, err)
	if len(got.Items) != 1 || got.Items[0].MedicineName != "Augmentin" {
		t.Fatalf("history lost after archiving: %+v", got.Items)
	}
}

func TestPurchaseReceivingUpdatesStockOnce(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Amoxil", "")
	e.invoiceSeq++
	draft, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: "SUP-77", PurchaseDate: e.app.today(), Discount: mustMoney("10"), AdditionalCosts: mustMoney("5"),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "L1", ExpiryDate: date("2027-05-01"), Quantity: 100, UnitCost: mustMoney("2.50"), UnitPrice: mustMoney("4")}},
	})
	must(t, err)
	if draft.Status != domain.PurchaseDraft || draft.Subtotal != mustMoney("250") || draft.Total != mustMoney("245") {
		t.Fatalf("draft totals wrong: %+v", draft)
	}
	// A draft must not touch stock.
	if n := e.count(`SELECT COUNT(*) FROM batches`); n != 0 {
		t.Fatalf("draft created %d batches", n)
	}

	received, err := e.app.ReceivePurchase(e.ctx, e.admin, draft.ID)
	must(t, err)
	if received.Status != domain.PurchaseReceived || e.batchQty(received.Items[0].BatchID) != 100 {
		t.Fatalf("receiving did not add stock: %+v", received)
	}
	if n := e.count(`SELECT COUNT(*) FROM stock_movements WHERE kind='purchase_receipt'`); n != 1 {
		t.Fatalf("expected 1 receipt movement, got %d", n)
	}

	// Receiving again must fail and must not double the stock.
	if _, err := e.app.ReceivePurchase(e.ctx, e.admin, draft.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("second receive must be a conflict, got %v", err)
	}
	if got := e.batchQty(received.Items[0].BatchID); got != 100 {
		t.Fatalf("stock changed to %d after a refused second receive", got)
	}
	// A received purchase can no longer be edited as a draft.
	received.Notes = "changed"
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, received); err == nil {
		t.Fatal("editing a received purchase must be refused")
	}
}

func TestPurchaseValidationAndDuplicateInvoice(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Zyrtec", "")
	item := func(expiry string, qty int64) []domain.PurchaseItem {
		return []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "Z1", ExpiryDate: date(expiry), Quantity: qty, UnitCost: 100, UnitPrice: 150}}
	}
	base := domain.Purchase{SupplierID: e.supplierID, InvoiceNumber: "DUP-1", PurchaseDate: e.app.today()}

	bad := base
	bad.Items = item("2025-01-01", 5) // already expired
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, bad); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("expired stock must be rejected: %v", err)
	}
	bad.Items = item("2027-01-01", 0)
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, bad); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("zero quantity must be rejected: %v", err)
	}
	bad.Items = item("2027-01-01", -4)
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, bad); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("negative quantity must be rejected: %v", err)
	}
	empty := base
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, empty); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a purchase with no items must be rejected: %v", err)
	}

	ok := base
	ok.Items = item("2027-01-01", 5)
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, ok); err != nil {
		t.Fatal(err)
	}
	ok.Items = item("2027-01-01", 5)
	if _, err := e.app.SaveDraftPurchase(e.ctx, e.admin, ok); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("the same supplier invoice twice must be a conflict, got %v", err)
	}
}

func TestPurchaseReceiveFailureLeavesNoPartialStock(t *testing.T) {
	e := newEnv(t)
	m1, m2 := e.medicine("A", ""), e.medicine("B", "")
	draft, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{
		SupplierID: e.supplierID, InvoiceNumber: "ATOMIC", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{
			{MedicineID: m1.ID, BatchNo: "X1", ExpiryDate: date("2027-01-01"), Quantity: 10, UnitCost: 100, UnitPrice: 200},
			{MedicineID: m2.ID, BatchNo: "X2", ExpiryDate: date("2027-01-01"), Quantity: 10, UnitCost: 100, UnitPrice: 200},
		},
	})
	must(t, err)

	calls := 0
	e.app.failAt = func(step string) error {
		if step == "after_receive_item" {
			calls++
			if calls == 2 { // fail after the first item was fully written
				return errors.New("simulated disk failure")
			}
		}
		return nil
	}
	if _, err := e.app.ReceivePurchase(e.ctx, e.admin, draft.ID); err == nil {
		t.Fatal("the simulated failure should surface as an error")
	}
	e.app.failAt = nil

	if n := e.count(`SELECT COUNT(*) FROM batches`); n != 0 {
		t.Fatalf("rollback failed: %d batches exist", n)
	}
	if n := e.count(`SELECT COUNT(*) FROM stock_movements`); n != 0 {
		t.Fatalf("rollback failed: %d movements exist", n)
	}
	p, _ := e.app.GetPurchase(e.ctx, e.admin, draft.ID)
	if p.Status != domain.PurchaseDraft {
		t.Fatalf("purchase should still be a draft, is %s", p.Status)
	}
	// And the receive can be retried successfully.
	if _, err := e.app.ReceivePurchase(e.ctx, e.admin, draft.ID); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if n := e.count(`SELECT COUNT(*) FROM batches`); n != 2 {
		t.Fatalf("expected 2 batches after retry, got %d", n)
	}
}

func TestCancelPurchase(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Cancelme", "")

	// Draft: simple cancel, needs a reason.
	d, err := e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{SupplierID: e.supplierID, InvoiceNumber: "C1", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "C", ExpiryDate: date("2027-01-01"), Quantity: 5, UnitCost: 100, UnitPrice: 150}}})
	must(t, err)
	if err := e.app.CancelPurchase(e.ctx, e.admin, d.ID, " "); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("reason required: %v", err)
	}
	must(t, e.app.CancelPurchase(e.ctx, e.admin, d.ID, "typed wrong supplier"))
	if _, err := e.app.ReceivePurchase(e.ctx, e.admin, d.ID); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("a cancelled purchase cannot be received: %v", err)
	}

	// Received and untouched: stock is reversed.
	b1 := e.stock(m, "R1", "2027-01-01", 30, "1", "2")
	var pid int64
	e.app.db.QueryRow(`SELECT purchase_id FROM batches WHERE id = ?`, b1).Scan(&pid)
	must(t, e.app.CancelPurchase(e.ctx, e.admin, pid, "supplier sent wrong goods"))
	if e.batchQty(b1) != 0 {
		t.Fatalf("stock not reversed: %d", e.batchQty(b1))
	}
	// Received and partly sold: cancellation refused.
	b2 := e.stock(m, "R2", "2027-01-01", 30, "1", "2")
	e.sellOK([]CartLine{{m.ID, 5}}, "50")
	e.app.db.QueryRow(`SELECT purchase_id FROM batches WHERE id = ?`, b2).Scan(&pid)
	if err := e.app.CancelPurchase(e.ctx, e.admin, pid, "oops"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("cancelling a purchase whose stock was sold must be refused: %v", err)
	}
	if e.batchQty(b2) != 25 {
		t.Fatalf("stock changed by refused cancellation: %d", e.batchQty(b2))
	}
}

func TestSupplierPayments(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("PayMe", "")
	b := e.stock(m, "P1", "2027-01-01", 10, "10.00", "15.00") // total Rs 100.00
	var pid int64
	e.app.db.QueryRow(`SELECT purchase_id FROM batches WHERE id = ?`, b).Scan(&pid)

	must(t, e.app.RecordSupplierPayment(e.ctx, e.admin, pid, mustMoney("40")))
	p, _ := e.app.GetPurchase(e.ctx, e.admin, pid)
	if p.PaymentStatus != domain.PayPartial || p.AmountPaid != mustMoney("40") {
		t.Fatalf("partial payment wrong: %+v", p)
	}
	if err := e.app.RecordSupplierPayment(e.ctx, e.admin, pid, mustMoney("60.01")); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("overpayment must be rejected: %v", err)
	}
	if err := e.app.RecordSupplierPayment(e.ctx, e.admin, pid, 0); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("zero payment must be rejected: %v", err)
	}
	must(t, e.app.RecordSupplierPayment(e.ctx, e.admin, pid, mustMoney("60")))
	p, _ = e.app.GetPurchase(e.ctx, e.admin, pid)
	if p.PaymentStatus != domain.PayPaid {
		t.Fatalf("fully paid status wrong: %+v", p)
	}
}

func TestSupplierManagement(t *testing.T) {
	e := newEnv(t)
	s, err := e.app.CreateSupplier(e.ctx, e.admin, domain.Supplier{Name: "Alpha Pharma", Phone: "0300-1234567", Address: "Karachi"})
	must(t, err)
	if _, err := e.app.CreateSupplier(e.ctx, e.admin, domain.Supplier{}); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("supplier name required: %v", err)
	}
	s.Notes = "preferred"
	must(t, e.app.UpdateSupplier(e.ctx, e.admin, s))
	found, _ := e.app.ListSuppliers(e.ctx, e.admin, "alpha", false)
	if len(found) != 1 || found[0].Notes != "preferred" {
		t.Fatalf("search/update failed: %+v", found)
	}
	// Used suppliers are archived, never deleted; purchase history remains.
	m := e.medicine("S", "")
	_, err = e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{SupplierID: s.ID, InvoiceNumber: "AL-1", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "B", ExpiryDate: date("2027-01-01"), Quantity: 1, UnitCost: 1, UnitPrice: 2}}})
	must(t, err)
	must(t, e.app.ArchiveSupplier(e.ctx, e.admin, s.ID))
	hist, err := e.app.SupplierPurchases(e.ctx, e.admin, s.ID)
	must(t, err)
	if len(hist) != 1 {
		t.Fatalf("purchase history lost: %d", len(hist))
	}
	if list, _ := e.app.ListSuppliers(e.ctx, e.admin, "alpha", false); len(list) != 0 {
		t.Fatal("archived supplier still listed")
	}
	// New purchases from an archived supplier are refused.
	_, err = e.app.SaveDraftPurchase(e.ctx, e.admin, domain.Purchase{SupplierID: s.ID, InvoiceNumber: "AL-2", PurchaseDate: e.app.today(),
		Items: []domain.PurchaseItem{{MedicineID: m.ID, BatchNo: "B", ExpiryDate: date("2027-01-01"), Quantity: 1, UnitCost: 1, UnitPrice: 2}}})
	if !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("archived supplier must be refused: %v", err)
	}
}

func TestStockAdjustments(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Adjustable", "")
	b := e.stock(m, "A1", "2027-01-01", 10, "1", "2")

	if err := e.app.AdjustStock(e.ctx, e.admin, b, -3, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("a reason is mandatory: %v", err)
	}
	if err := e.app.AdjustStock(e.ctx, e.admin, b, 0, "nothing"); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("zero adjustment rejected: %v", err)
	}
	if err := e.app.AdjustStock(e.ctx, e.admin, b, -11, "count error"); !errors.Is(err, domain.ErrInsufficientStock) {
		t.Fatalf("stock must never go negative: %v", err)
	}
	if e.batchQty(b) != 10 {
		t.Fatalf("quantity changed by a refused adjustment: %d", e.batchQty(b))
	}
	must(t, e.app.AdjustStock(e.ctx, e.admin, b, -4, "damaged in transit"))
	must(t, e.app.AdjustStock(e.ctx, e.admin, b, 2, "found in storeroom"))
	if e.batchQty(b) != 8 {
		t.Fatalf("quantity = %d, want 8", e.batchQty(b))
	}
	moves, err := e.app.StockMovementReport(e.ctx, e.admin, e.app.today(), e.app.today(), m.ID)
	must(t, err)
	var adj int
	for _, mv := range moves {
		if mv.Kind == domain.MoveAdjustment {
			adj++
			if mv.Username != "admin" || mv.Reason == "" {
				t.Errorf("movement must record who and why: %+v", mv)
			}
		}
	}
	if adj != 2 {
		t.Fatalf("expected 2 adjustment movements, got %d", adj)
	}
}

func TestLowStockAndExpiryAlerts(t *testing.T) {
	e := newEnv(t)
	low := e.medicine("LowOne", "")
	fine := e.medicine("FineOne", "")
	e.stock(low, "L1", "2028-01-01", 8, "1", "2")   // threshold 10 -> low
	e.stock(fine, "F1", "2028-01-01", 50, "1", "2") // plenty
	e.stock(fine, "F2", "2026-12-15", 5, "1", "2")  // expires in 54 days -> near expiry (default 90)

	rows, err := e.app.LowStockReport(e.ctx, e.admin)
	must(t, err)
	if len(rows) != 1 || rows[0].Name != "LowOne" {
		t.Fatalf("low stock report wrong: %+v", rows)
	}
	expired, near, err := e.app.ExpiryReport(e.ctx, e.admin)
	must(t, err)
	if len(expired) != 0 || len(near) != 1 || near[0].BatchNo != "F2" {
		t.Fatalf("expiry report wrong: expired=%d near=%+v", len(expired), near)
	}
	// Move time forward: F2 expires.
	e.jump(date("2026-12-20"))
	expired, near, _ = e.app.ExpiryReport(e.ctx, e.admin)
	if len(expired) != 1 || expired[0].BatchNo != "F2" || len(near) != 0 {
		t.Fatalf("expired stock not identified: expired=%v near=%v", expired, near)
	}
	// Expired stock no longer counts as sellable: FineOne is 50 sellable, 5 expired.
	stock, _ := e.app.StockReport(e.ctx, e.admin, false)
	for _, r := range stock {
		if r.Name == "FineOne" && (r.SellableQty != 50 || r.ExpiredQty != 5) {
			t.Fatalf("stock split wrong: %+v", r)
		}
	}
}

func TestQuarantineAndRecallListing(t *testing.T) {
	e := newEnv(t)
	m := e.medicine("Recallable", "")
	b := e.stock(m, "RC1", "2027-06-01", 20, "1", "2")
	if err := e.app.RecallBatch(e.ctx, e.admin, b, ""); !errors.Is(err, domain.ErrValidation) {
		t.Fatalf("recall needs a reason: %v", err)
	}
	must(t, e.app.RecallBatch(e.ctx, e.admin, b, "manufacturer notice 14/10"))
	batches, err := e.app.ListBatches(e.ctx, e.admin, repository.BatchFilter{MedicineID: m.ID, Status: domain.BatchRecalled})
	must(t, err)
	if len(batches) != 1 {
		t.Fatalf("recalled batch not listed: %d", len(batches))
	}
}
