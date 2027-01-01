package ui

import (
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

func TestExpensesFiltersAndDeleteConfirmation(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")
	g.login("owner", "OwnerPass123")
	tok := g.ui.token
	current, err := g.app.CreateExpense(g.ctx, tok, domain.Expense{
		Category: "Rent", Description: "Current pharmacy rent", Amount: money.Money(123450),
		ExpenseDate: g.app.Today().AddDate(0, 0, -5), PaymentMethod: domain.PayCard,
	})
	must(t, err)
	_, err = g.app.CreateExpense(g.ctx, tok, domain.Expense{
		Category: "Utilities", Description: "Older bill", Amount: money.Money(5000),
		ExpenseDate: g.app.Today().AddDate(0, 0, -45), PaymentMethod: domain.PayOther,
	})
	must(t, err)

	test.Tap(g.ui.navBtns["expenses"])
	root := g.content()
	if g.ui.current != "expenses" {
		t.Fatalf("current screen = %q, want expenses", g.ui.current)
	}
	for _, label := range []string{"Expenses", "Category or description", "From", "To"} {
		if !hasText(root, label) {
			t.Errorf("Expenses screen is missing %q", label)
		}
	}
	var table *dataTable
	var search *widget.Entry
	walk(root, func(o fyne.CanvasObject) {
		if candidate, ok := o.(*dataTable); ok && len(candidate.cols) == 7 {
			table = candidate
		}
		if candidate, ok := o.(*widget.Entry); ok && candidate.PlaceHolder == "Filter by category or description..." {
			search = candidate
		}
	})
	if table == nil || len(table.rows) != 1 || table.rows[0][0] != current.ExpenseDate.Format(domain.DateLayout) {
		t.Fatalf("default date range should show only current expenses: %v", table)
	}
	if table.rows[0][3] != g.ui.fmtMoney(current.Amount) || table.rows[0][4] != "Card (external terminal)" {
		t.Errorf("expense row should use formatted amount and payment label: %v", table.rows[0])
	}
	if search == nil {
		t.Fatal("expense search field is missing")
	}
	for _, label := range []string{"Edit", "Delete"} {
		button := findButton(root, label)
		if button == nil || !button.Disabled() {
			t.Errorf("%q should be disabled before selecting an expense", label)
		}
	}
	table.Select(widget.TableCellID{Row: 0, Col: 0})
	del := findButton(root, "Delete")
	if del == nil || del.Disabled() {
		t.Fatal("Delete should enable after selecting an expense")
	}
	test.Tap(del)
	confirmation := g.ui.win.Canvas().Overlays().Top()
	if confirmation == nil || findButton(confirmation, "Delete expense") == nil {
		t.Fatal("delete confirmation should name the action")
	}
	test.Tap(findButton(confirmation, "Cancel"))
	expenses, err := g.app.ListExpenses(g.ctx, tok, expenseFilterForTest(g.app.Today().AddDate(0, 0, -30), g.app.Today()))
	must(t, err)
	if len(expenses) != 1 || expenses[0].ID != current.ID {
		t.Fatal("cancelling delete confirmation should preserve the expense")
	}

	search.SetText("no match")
	if !hasText(root, "No expenses match your search") || findButton(root, "Clear search") == nil {
		t.Fatal("no-match state should explain the query and offer Clear search")
	}
	test.Tap(findButton(root, "Clear search"))
	if search.Text != "" || g.ui.win.Canvas().Focused() != search {
		t.Fatal("Clear search should clear and focus the search field")
	}

	test.Tap(findButton(root, "Add expense"))
	form := g.ui.win.Canvas().Overlays().Top()
	if form == nil || !hasText(form, "Category *") || !hasText(form, "Amount *") || !hasText(form, "Paid by") {
		t.Fatal("Add expense should open a labelled form")
	}
	if entries := allEntries(form); len(entries) == 0 || g.ui.win.Canvas().Focused() != entries[0] {
		t.Fatal("expense form should focus the category field")
	}
	test.Tap(findButton(form, "Cancel"))
}

func expenseFilterForTest(from, to time.Time) repository.ExpenseFilter {
	return repository.ExpenseFilter{From: from, To: to}
}
