package application

import (
	"context"
	"fmt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// SeedDemoData adds sample medicines, one supplier and one received purchase
// so a new user can try the program. It is reachable ONLY when the program is
// started with the --demo flag (which uses a separate demo database) and it
// refuses to run if any medicine already exists. It creates no sales.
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
	sup, err := a.CreateSupplier(ctx, token, domain.Supplier{Name: "Demo Distributors", Phone: "000-0000000", Address: "Sample address"})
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
		items = append(items, domain.PurchaseItem{
			MedicineID: m.ID, BatchNo: fmt.Sprintf("DEMO-%02d", i+1), ExpiryDate: a.today().AddDate(0, d.monthsToExpiry, 0),
			Quantity: d.qty, UnitCost: demoMoney(d.cost), UnitPrice: demoMoney(d.price),
		})
	}
	p, err := a.SaveDraftPurchase(ctx, token, domain.Purchase{SupplierID: sup.ID, InvoiceNumber: "DEMO-INV-001", PurchaseDate: a.today(), Items: items, Notes: "demo data"})
	if err != nil {
		return err
	}
	if _, err := a.ReceivePurchase(ctx, token, p.ID); err != nil {
		return err
	}
	return a.audit(ctx, a.db, actor.ID, "demo.loaded", "settings", 0, "sample medicines and stock loaded")
}

// demoMoney parses the fixed amounts above; they are known to be valid.
func demoMoney(s string) money.Money {
	m, _ := money.Parse(s)
	return m
}
