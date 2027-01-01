package application

import (
	"context"
	"fmt"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// SeedDemoData adds a complete sample business year for a demo database:
// medicines, stock, suppliers, purchases, customers, sales, expenses,
// supplier/customer payments, cash sessions and adjustments.
func (a *App) SeedDemoData(ctx context.Context, token string) error {
	actor, err := a.authorize(ctx, token, domain.PermSettingsManage)
	if err != nil {
		return err
	}
	if !a.opts.Demo {
		return fmt.Errorf("%w: demo data can only be loaded when started with --demo", domain.ErrForbidden)
	}
	meds, err := repository.ListMedicines(ctx, a.db, repository.MedicineFilter{IncludeArchived: true, Limit: 1}, a.today())
	if err != nil {
		return err
	}
	if len(meds) > 0 {
		return fmt.Errorf("%w: demo data can only be loaded into an empty database", domain.ErrConflict)
	}
	lastYear := a.today().AddDate(-1, 0, 0)
	sup, err := a.CreateSupplier(ctx, token, domain.Supplier{Name: "Demo Distributors", Phone: "000-0000000", Address: "Sample address"})
	if err != nil {
		return err
	}
	secondSup, err := a.CreateSupplier(ctx, token, domain.Supplier{Name: "Demo Regional Supplier", Phone: "0300-0000009", Address: "Sample warehouse"})
	if err != nil {
		return err
	}
	customerA, err := a.CreateCustomer(ctx, token, domain.Customer{Name: "Demo Clinic", Phone: "0300-0000001", CreditLimit: demoMoney("5000.00")})
	if err != nil {
		return err
	}
	customerB, err := a.CreateCustomer(ctx, token, domain.Customer{Name: "Demo Family Account", Phone: "0300-0000002", CreditLimit: demoMoney("3000.00")})
	if err != nil {
		return err
	}
	type demoMed struct {
		name, generic, strength, form, unit, barcode string
		perPack                                      int64
		cost, price                                  string
		qty                                          int64
		monthsToExpiry                               int
	}
	demo := []demoMed{
		{"Paracetamol 500mg", "Paracetamol", "500 mg", "Tablet", "tablet", "9000000000011", 10, "1.20", "2.00", 500, 18},
		{"Ibuprofen 400mg", "Ibuprofen", "400 mg", "Tablet", "tablet", "9000000000028", 10, "2.50", "4.00", 300, 14},
		{"Amoxicillin 500mg", "Amoxicillin", "500 mg", "Capsule", "capsule", "9000000000035", 10, "8.00", "12.00", 200, 10},
		{"Cough Syrup 100ml", "Dextromethorphan", "100 ml", "Syrup", "bottle", "9000000000042", 1, "140.00", "220.00", 40, 8},
		{"Cetirizine 10mg", "Cetirizine", "10 mg", "Tablet", "tablet", "9000000000059", 10, "1.80", "3.00", 250, 20},
		{"Insulin Pen (sample)", "Insulin", "100 IU/ml", "Injection", "pen", "9000000000066", 1, "950.00", "1300.00", 8, 5},
		{"Vitamin C 500mg", "Ascorbic acid", "500 mg", "Tablet", "tablet", "9000000000073", 10, "1.00", "1.80", 6, 1}, // low stock and near expiry on purpose
	}
	var items []domain.PurchaseItem
	var medicineIDs []int64
	for i, d := range demo {
		pack := ""
		if d.perPack > 1 {
			pack = "strip"
		}
		m, err := a.CreateMedicine(ctx, token, domain.Medicine{Name: d.name, GenericName: d.generic, Strength: d.strength, DosageForm: d.form,
			StockUnit: d.unit, Barcode: d.barcode, UnitsPerPack: d.perPack, PackName: pack, ReorderThreshold: 20})
		if err != nil {
			return err
		}
		medicineIDs = append(medicineIDs, m.ID)
		items = append(items, domain.PurchaseItem{
			MedicineID: m.ID, BatchNo: fmt.Sprintf("DEMO-%02d", i+1), ExpiryDate: a.today().AddDate(0, d.monthsToExpiry, 0),
			Quantity: d.qty, UnitCost: demoMoney(d.cost), UnitPrice: demoMoney(d.price),
		})
	}
	p, err := a.SaveDraftPurchase(ctx, token, domain.Purchase{SupplierID: sup.ID, InvoiceNumber: "DEMO-INV-001", PurchaseDate: lastYear, Items: items, Notes: "demo data"})
	if err != nil {
		return err
	}
	if _, err := a.ReceivePurchase(ctx, token, p.ID); err != nil {
		return err
	}
	if err := repository.WithTx(ctx, a.db, func(tx repoTx) error {
		type saleLine struct {
			batch domain.Batch
			qty   int64
		}
		var creditSales []domain.Sale
		var firstSale *domain.Sale
		var linesByMedicine = make(map[int64]saleLine)
		for _, medicineID := range medicineIDs {
			batches, err := repository.ListBatches(ctx, tx, repository.BatchFilter{
				MedicineID: medicineID, Today: lastYear, IncludeEmpty: false, Limit: 1,
			})
			if err != nil {
				return err
			}
			if len(batches) == 0 {
				continue
			}
			linesByMedicine[medicineID] = saleLine{batch: batches[0], qty: 1}
		}
		if len(linesByMedicine) < 2 {
			return fmt.Errorf("demo stock is missing required medicine batches")
		}

		for month := 1; month <= 12; month++ {
			saleDate := time.Date(lastYear.Year(), time.Month(month), 15, 10, 0, 0, 0, time.UTC)
			firstIndex := (month - 1) % len(medicineIDs)
			secondIndex := (firstIndex + 1) % len(medicineIDs)
			first, ok := linesByMedicine[medicineIDs[firstIndex]]
			if !ok {
				first = linesByMedicine[medicineIDs[0]]
			}
			second, ok := linesByMedicine[medicineIDs[secondIndex]]
			if !ok {
				second = linesByMedicine[medicineIDs[1]]
			}
			first.qty = int64(2 + (month % 3))
			second.qty = int64(1 + (month % 2))

			firstLineTotal, err := first.batch.UnitPrice.Mul(first.qty)
			if err != nil {
				return err
			}
			secondLineTotal, err := second.batch.UnitPrice.Mul(second.qty)
			if err != nil {
				return err
			}
			saleItems := []domain.SaleItem{
				{MedicineID: first.batch.MedicineID, BatchID: first.batch.ID, Quantity: first.qty,
					UnitPrice: first.batch.UnitPrice, UnitCost: first.batch.UnitCost,
					LineTotal: firstLineTotal},
				{MedicineID: second.batch.MedicineID, BatchID: second.batch.ID, Quantity: second.qty,
					UnitPrice: second.batch.UnitPrice, UnitCost: second.batch.UnitCost,
					LineTotal: secondLineTotal},
			}
			subtotal, err := saleItems[0].LineTotal.Add(saleItems[1].LineTotal)
			if err != nil {
				return err
			}

			customerID := int64(0)
			customerName := ""
			amountPaid := subtotal
			dueAmount := money.Money(0)
			paymentStatus := domain.SalePaid
			if month%4 == 0 {
				if month%8 == 0 {
					customerID, customerName = customerA.ID, customerA.Name
				} else {
					customerID, customerName = customerB.ID, customerB.Name
				}
				amountPaid = 0
				dueAmount = subtotal
				paymentStatus = domain.SaleDue
			}

			sale := domain.Sale{
				ReceiptNumber: fmt.Sprintf("DEMO-RCT-%04d-%02d", lastYear.Year(), month),
				SubmissionID:  fmt.Sprintf("DEMO-SALE-%04d-%02d", lastYear.Year(), month),
				CashierID:     actor.ID, CustomerID: customerID, CustomerName: customerName,
				Status: domain.SaleCompleted, Subtotal: subtotal, Total: subtotal,
				AmountPaid: amountPaid, DueAmount: dueAmount, PaymentStatus: paymentStatus,
				Notes: "Generated demo sale", CreatedAt: saleDate, Items: saleItems,
			}
			if amountPaid > 0 {
				sale.Payment = domain.Payment{Method: domain.PayCash, Amount: amountPaid,
					Tendered: amountPaid, CreatedAt: saleDate}
				sale.Payments = []domain.Payment{sale.Payment}
			}
			if err := repository.InsertSale(ctx, tx, &sale); err != nil {
				return err
			}
			if firstSale == nil {
				saved := sale
				firstSale = &saved
			}
			if sale.DueAmount > 0 {
				saved := sale
				creditSales = append(creditSales, saved)
			}
			for _, item := range sale.Items {
				after, err := repository.ChangeBatchQuantity(ctx, tx, item.BatchID, -item.Quantity, saleDate)
				if err != nil {
					return err
				}
				if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
					BatchID: item.BatchID, MedicineID: item.MedicineID, Kind: domain.MoveSale,
					QuantityDelta: -item.Quantity, QuantityAfter: after, RefType: "sale",
					RefID: sale.ID, Reason: sale.ReceiptNumber, UserID: actor.ID,
				}, saleDate); err != nil {
					return err
				}
			}
		}

		for month := 1; month <= 12; month++ {
			monthDate := time.Date(lastYear.Year(), time.Month(month), 10, 9, 0, 0, 0, time.UTC)
			open := domain.CashSession{
				OpeningCash: demoMoney("5000.00"),
				OpenedBy:    actor.ID,
				Notes:       "Generated demo cash session",
			}
			if err := repository.InsertCashSession(ctx, tx, &open, monthDate); err != nil {
				return err
			}
			closeDate := time.Date(lastYear.Year(), time.Month(month), 10, 18, 0, 0, 0, time.UTC)
			closing, err := demoMoney("5200.00").Add(demoMoney(fmt.Sprintf("%d.00", month)))
			if err != nil {
				return err
			}
			if err := repository.CloseCashSession(ctx, tx, open.ID,
				closing, closing, 0, "Generated demo cash-up", actor.ID, closeDate); err != nil {
				return err
			}
			if month%3 == 0 {
				adjustment := domain.CashAdjustment{
					SessionID: open.ID,
					Amount:    demoMoney("100.00"),
					Reason:    "Demo paid in",
					CreatedBy: actor.ID,
				}
				if err := repository.InsertCashAdjustment(ctx, tx, &adjustment, closeDate); err != nil {
					return err
				}
			}

			expenses := []struct {
				category, description string
				amount                money.Money
			}{
				{"Rent", "Monthly shop rent", demoMoney("2500.00")},
				{"Utilities", "Electricity and water", demoMoney("600.00")},
				{"Transport", "Stock delivery costs", demoMoney("350.00")},
			}
			expense := expenses[(month-1)%len(expenses)]
			exp := domain.Expense{
				Category: expense.category, Description: expense.description,
				Amount: expense.amount, ExpenseDate: monthDate,
				PaymentMethod: domain.PayCash, CashSessionID: open.ID, CreatedBy: actor.ID,
			}
			if err := repository.InsertExpense(ctx, tx, &exp, monthDate); err != nil {
				return err
			}

			purchaseMed := medicineIDs[(month-1)%len(medicineIDs)]
			purchaseMed2 := medicineIDs[month%len(medicineIDs)]
			lineQty1 := int64(20 + month)
			lineQty2 := int64(10 + month)
			purchase := domain.Purchase{
				SupplierID:    secondSup.ID,
				InvoiceNumber: fmt.Sprintf("DEMO-SUP-%04d-%02d", lastYear.Year(), month),
				PurchaseDate:  monthDate, Status: domain.PurchaseDraft,
				PaymentStatus: domain.PayUnpaid, Notes: "Generated monthly demo purchase",
				CreatedBy: actor.ID,
				Items: []domain.PurchaseItem{
					{MedicineID: purchaseMed, BatchNo: fmt.Sprintf("DEMO-Y1-%02d-A", month),
						ExpiryDate: monthDate.AddDate(2, 0, 0), Quantity: lineQty1,
						UnitCost: demoMoney("1.50"), UnitPrice: demoMoney("3.00")},
					{MedicineID: purchaseMed2, BatchNo: fmt.Sprintf("DEMO-Y1-%02d-B", month),
						ExpiryDate: monthDate.AddDate(2, 6, 0), Quantity: lineQty2,
						UnitCost: demoMoney("2.50"), UnitPrice: demoMoney("5.00")},
				},
			}
			if err := purchase.CalcTotals(); err != nil {
				return err
			}
			purchaseNumber, err := repository.NextNumber(ctx, tx, "purchase")
			if err != nil {
				return err
			}
			purchase.PurchaseNumber = fmt.Sprintf("PUR-%06d", purchaseNumber)
			if err := repository.InsertPurchase(ctx, tx, &purchase, monthDate); err != nil {
				return err
			}
			if err := repository.MarkPurchaseReceived(ctx, tx, purchase.ID, actor.ID, monthDate); err != nil {
				return err
			}
			for i := range purchase.Items {
				item := &purchase.Items[i]
				batch := domain.Batch{
					MedicineID: item.MedicineID, BatchNo: item.BatchNo, ExpiryDate: item.ExpiryDate,
					UnitCost: item.UnitCost, UnitPrice: item.UnitPrice, Quantity: item.Quantity,
					Status: domain.BatchAvailable, SupplierID: secondSup.ID, PurchaseID: purchase.ID,
					Notes: "Generated demo monthly purchase",
				}
				if err := repository.InsertBatch(ctx, tx, &batch, monthDate); err != nil {
					return err
				}
				if err := repository.SetPurchaseItemBatch(ctx, tx, item.ID, batch.ID); err != nil {
					return err
				}
				if err := repository.InsertMovement(ctx, tx, domain.StockMovement{
					BatchID: batch.ID, MedicineID: batch.MedicineID, Kind: domain.MovePurchaseReceipt,
					QuantityDelta: batch.Quantity, QuantityAfter: batch.Quantity, RefType: "purchase",
					RefID: purchase.ID, Reason: "purchase " + purchase.PurchaseNumber, UserID: actor.ID,
				}, monthDate); err != nil {
					return err
				}
			}
			paid := purchase.Total
			payStatus := domain.PayPaid
			if month%3 != 0 {
				paid = purchase.Total / 2
				payStatus = domain.PayPartial
			}
			if err := repository.UpdatePurchasePayment(ctx, tx, purchase.ID, paid, payStatus, monthDate); err != nil {
				return err
			}
			supplierPayment := domain.SupplierPayment{
				SupplierID: secondSup.ID, PurchaseID: purchase.ID, Amount: paid,
				Kind: "payment", Method: domain.PayCash,
				Reference: fmt.Sprintf("DEMO-PAY-%02d", month), Notes: "Generated demo supplier payment",
				CashSessionID: open.ID, CreatedBy: actor.ID,
			}
			if err := repository.InsertSupplierPayment(ctx, tx, &supplierPayment, monthDate); err != nil {
				return err
			}
		}

		for i, sale := range creditSales {
			paymentAmount := sale.DueAmount
			paymentDate := sale.CreatedAt.AddDate(0, 1, 0)
			if i%2 == 1 {
				paymentAmount = sale.DueAmount / 2
			}
			payment := domain.CustomerPayment{
				CustomerID: sale.CustomerID, Amount: paymentAmount,
				Method: domain.PayCash, Reference: fmt.Sprintf("DEMO-CUST-%02d", i+1),
				Notes: "Generated demo customer payment", CreatedBy: actor.ID,
			}
			if err := repository.InsertCustomerPayment(ctx, tx, &payment, paymentDate); err != nil {
				return err
			}
			if err := repository.InsertCustomerAllocation(ctx, tx, payment.ID, sale.ID, paymentAmount); err != nil {
				return err
			}
			paidStatus := domain.SalePartial
			if paymentAmount == sale.DueAmount {
				paidStatus = domain.SalePaid
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE sales SET amount_paid=?, due_amount=?, payment_status=? WHERE id=?`,
				int64(paymentAmount), int64(sale.DueAmount-paymentAmount), string(paidStatus), sale.ID); err != nil {
				return err
			}
		}

		if firstSale != nil && len(firstSale.Items) > 0 {
			item := firstSale.Items[0]
			quarantine := domain.Batch{
				MedicineID: item.MedicineID, BatchNo: "DEMO-RETURN-QUARANTINE",
				ExpiryDate: item.ExpiryDate, UnitCost: item.UnitCost, UnitPrice: item.UnitPrice,
				Quantity: 1, Status: domain.BatchQuarantine,
				Notes: "Generated demo return quarantine batch",
			}
			if err := repository.InsertBatch(ctx, tx, &quarantine, firstSale.CreatedAt.AddDate(0, 0, 5)); err != nil {
				return err
			}
			customerID := firstSale.CustomerID
			refundMethod := domain.PayCash
			creditApplied := money.Money(0)
			cashRefund := item.UnitPrice
			if customerID > 0 {
				creditApplied = item.UnitPrice
				cashRefund = 0
				refundMethod = domain.PayCard
			}
			demoReturn := domain.Return{
				ReturnNumber: "DEMO-RET-000001", SaleID: firstSale.ID, Kind: "return",
				Reason: "Generated demo customer return", RefundMethod: refundMethod,
				RefundAmount: item.UnitPrice, RefundNetAmount: item.UnitPrice,
				CreditApplied: creditApplied, CashRefund: cashRefund, CreatedBy: actor.ID,
				Items: []domain.ReturnItem{{SaleItemID: item.ID, Quantity: 1, QuarantineBatchID: quarantine.ID}},
			}
			if err := repository.InsertReturn(ctx, tx, &demoReturn, firstSale.CreatedAt.AddDate(0, 0, 5)); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE sale_items SET returned_quantity=1 WHERE id=?`, item.ID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE sales SET status='partially_returned' WHERE id=?`, firstSale.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	return a.audit(ctx, a.db, actor.ID, "demo.loaded", "settings", 0, "complete sample year with medicines, stock, purchases, sales, customers, expenses, payments, cash sessions and returns loaded")
}

// demoMoney parses the fixed amounts above; they are known to be valid.
func demoMoney(s string) money.Money {
	m, _ := money.Parse(s)
	return m
}
