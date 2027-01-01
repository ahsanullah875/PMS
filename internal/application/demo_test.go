package application

import (
	"testing"

	"pharmacy-pos/internal/infrastructure/repository"
)

func TestSeedDemoDataAddsPreviousYearSales(t *testing.T) {
	e := newEnv(t)
	e.app.opts.Demo = true

	if err := e.app.SeedDemoData(e.ctx, e.admin); err != nil {
		t.Fatalf("SeedDemoData: %v", err)
	}
	sales, err := e.app.ListSales(e.ctx, e.admin, repository.SaleFilter{NoLimit: true})
	if err != nil {
		t.Fatalf("ListSales: %v", err)
	}
	if len(sales) != 12 {
		t.Fatalf("demo sales = %d, want 12", len(sales))
	}

	customers, err := e.app.ListCustomers(e.ctx, e.admin, "Demo", true)
	if err != nil {
		t.Fatalf("ListCustomers: %v", err)
	}
	if len(customers) != 2 {
		t.Fatalf("demo customers = %d, want 2", len(customers))
	}

	medicines, err := e.app.ListMedicines(e.ctx, e.admin, "", true)
	if err != nil {
		t.Fatalf("ListMedicines: %v", err)
	}
	if len(medicines) != 7 {
		t.Fatalf("demo medicines = %d, want 7", len(medicines))
	}

	purchases, err := e.app.ListPurchases(e.ctx, e.admin, repository.PurchaseFilter{NoLimit: true})
	if err != nil {
		t.Fatalf("ListPurchases: %v", err)
	}
	if len(purchases) != 13 {
		t.Fatalf("demo purchases = %d, want 13", len(purchases))
	}

	expenses, err := e.app.ListExpenses(e.ctx, e.admin, repository.ExpenseFilter{NoLimit: true})
	if err != nil {
		t.Fatalf("ListExpenses: %v", err)
	}
	if len(expenses) != 12 {
		t.Fatalf("demo expenses = %d, want 12", len(expenses))
	}

	cashSessions, err := e.app.ListCashSessions(e.ctx, e.admin)
	if err != nil {
		t.Fatalf("ListCashSessions: %v", err)
	}
	if len(cashSessions) != 12 {
		t.Fatalf("demo cash sessions = %d, want 12", len(cashSessions))
	}
}
