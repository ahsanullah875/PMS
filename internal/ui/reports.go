package ui

import (
	"fmt"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

type reportDef struct {
	name      string
	needsDate bool
	note      string
	run       func(from, to time.Time) (application.Table, error)
}

func (u *UI) reportDefs() []reportDef {
	loc := u.app.Location()
	return []reportDef{
		{"Daily sales", true, "Sales are counted on the day of the sale; refunds are counted on the day the refund was given. Net is money taken minus money paid out that day.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.DailySalesReport(u.ctx(), u.token, f, t)
				return application.DailySalesTable(r), err
			}},
		{"Sales history", true, "", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.SalesHistoryReport(u.ctx(), u.token, f, t, "")
			return application.SalesHistoryTable(r, loc), err
		}},
		{"Sales by medicine", true, "Revenue is at selling price before sale-level discounts and tax.", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.SalesByMedicineReport(u.ctx(), u.token, f, t)
			return application.SalesByMedicineTable(r), err
		}},
		{"Stock on hand", false, "Valuation uses the recorded purchase cost of every unit on hand (including quarantined and expired units).", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.StockReport(u.ctx(), u.token, false)
			return application.StockTable(r), err
		}},
		{"Low-stock medicines", false, "Medicines whose sellable stock is at or below their reorder threshold.", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.LowStockReport(u.ctx(), u.token)
			return application.LowStockTable(r), err
		}},
		{"Near-expiry batches", false, "Batches expiring within the alert period set in Settings.", func(f, t time.Time) (application.Table, error) {
			_, near, err := u.app.ExpiryReport(u.ctx(), u.token)
			return application.BatchesTable("Near-expiry batches", near), err
		}},
		{"Expired batches", false, "Expired stock must be removed from sale and disposed of according to your local rules (use Adjust stock to record disposal).", func(f, t time.Time) (application.Table, error) {
			exp, _, err := u.app.ExpiryReport(u.ctx(), u.token)
			return application.BatchesTable("Expired batches", exp), err
		}},
		{"Purchase history", true, "", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.PurchaseHistoryReport(u.ctx(), u.token, f, t)
			return application.PurchasesTable(r), err
		}},
		{"Supplier returns", true, "Stock returned to suppliers and credit notes/refunds recorded.", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.PurchaseReturnsReport(u.ctx(), u.token, f, t)
			return application.PurchaseReturnsTable(r, loc), err
		}},
		{"Customer balances", false, "Outstanding balances are the unpaid part of every sale. Available credit is the limit minus the outstanding balance.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.ListCustomers(u.ctx(), u.token, "", false)
				return application.CustomerBalancesTable(r), err
			}},
		{"Supplier balances", false, "Purchases minus supplier returns minus payments. A negative balance means the supplier owes you money.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.SupplierBalances(u.ctx(), u.token)
				return application.SupplierBalancesTable(r), err
			}},
		{"Expenses", true, "Operating expenses recorded in the period. These are also subtracted in the estimated net profit.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.ListExpenses(u.ctx(), u.token, repository.ExpenseFilter{From: f, To: t, NoLimit: true})
				return application.ExpensesTable(r), err
			}},
		{"Payments by method", true, "Money collected in the period (point-of-sale payments and customer account payments), grouped by method.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.PaymentBreakdownReport(u.ctx(), u.token, f, t)
				return application.PaymentBreakdownTable(r), err
			}},
		{"Stock movements", true, "Every addition and removal of stock, with who did it and why.", func(f, t time.Time) (application.Table, error) {
			r, err := u.app.StockMovementReport(u.ctx(), u.token, f, t, 0)
			return application.MovementsTable(r, loc), err
		}},
		{"Estimated gross profit", true, "ESTIMATE ONLY: based on recorded cost and selling price, then operating expenses are subtracted. It is not an accounting profit-and-loss statement and ignores expiry write-offs and other adjustments. Confirm tax and accounting treatment with a qualified accountant.",
			func(f, t time.Time) (application.Table, error) {
				r, err := u.app.ProfitReport(u.ctx(), u.token, f, t)
				return application.ProfitTable(r), err
			}},
		{"Audit log", true, "Who did what: logins, sales, stock changes, returns, settings.", func(f, t time.Time) (application.Table, error) {
			from, to := u.app.DayRange(f, t)
			r, err := u.app.AuditLog(u.ctx(), u.token, repository.AuditFilter{From: from, To: to, NoLimit: true})
			return application.AuditTable(r, loc), err
		}},
	}
}

func (u *UI) reportsScreen() fyne.CanvasObject {
	defs := u.reportDefs()
	var names []string
	for _, d := range defs {
		names = append(names, d.name)
	}
	kind := widget.NewSelect(names, nil)
	from := newDateEntry(u.app.Today().AddDate(0, 0, -6))
	to := newDateEntry(u.app.Today())
	note := hint("")
	table := newDataTable(nil, nil)
	var current application.Table

	run := func() {
		i := kind.SelectedIndex()
		if i < 0 {
			return
		}
		def := defs[i]
		f, t := u.app.Today(), u.app.Today()
		if def.needsDate {
			var err error
			if f, err = dateValue(from, "from date"); err != nil {
				u.fail(err)
				return
			}
			if t, err = dateValue(to, "to date"); err != nil {
				u.fail(err)
				return
			}
		}
		tb, err := def.run(f, t)
		if err != nil {
			u.fail(err)
			return
		}
		current = tb
		widths := make([]float32, len(tb.Columns))
		for c := range widths {
			widths[c] = 120
			if len(tb.Columns[c]) > 12 {
				widths[c] = float32(len(tb.Columns[c])) * 11
			}
			for _, r := range tb.Rows {
				if c < len(r) {
					if w := float32(len([]rune(r[c]))) * 9; w > widths[c] && w < 420 {
						widths[c] = w
					}
				}
			}
		}
		table.SetColumns(tb.Columns, widths)
		aligns := make([]fyne.TextAlign, len(tb.Columns))
		for c, col := range tb.Columns {
			l := strings.ToLower(col)
			if strings.Contains(l, "amount") || strings.Contains(l, "total") || strings.Contains(l, "price") ||
				strings.Contains(l, "cost") || strings.Contains(l, "value") || strings.Contains(l, "balance") ||
				strings.Contains(l, "subtotal") || strings.Contains(l, "tax") || strings.Contains(l, "net") ||
				strings.Contains(l, "paid") || strings.Contains(l, "due") || strings.Contains(l, "refund") ||
				strings.Contains(l, "discount") || strings.Contains(l, "opening") || strings.Contains(l, "expected") ||
				strings.Contains(l, "counted") || strings.Contains(l, "difference") {
				aligns[c] = fyne.TextAlignTrailing
			}
		}
		table.SetColumnAlignments(aligns)
		// Shrink wide columns so the whole report fits; extra width is shared
		// in proportion to the content-sized width of each column.
		minW := make([]float32, len(widths))
		weights := make([]float32, len(widths))
		for i, w := range widths {
			minW[i] = w * 0.6
			if minW[i] < 50 {
				minW[i] = 50
			}
			weights[i] = w
		}
		table.SetFlexibleColumns(minW, weights)
		table.SetRows(tb.Rows)
		note.SetText(def.note)
		if len(tb.Rows) == 0 {
			note.SetText("No records for this report and period. " + def.note)
		}
	}
	kind.OnChanged = func(string) { run() }
	kind.SetSelectedIndex(0)
	if want := u.reportsInitial; want != "" {
		u.reportsInitial = ""
		for i, d := range defs {
			if d.name == want {
				kind.SetSelectedIndex(i)
				break
			}
		}
	}

	runBtn := widget.NewButton("Show report", run)
	runBtn.Importance = widget.HighImportance
	export := widget.NewButton("Export CSV...", func() {
		if len(current.Columns) == 0 {
			u.info("Nothing to export", "Run a report first.")
			return
		}
		d := dialog.NewFileSave(func(w fyne.URIWriteCloser, err error) {
			if err != nil {
				u.fail(err)
				return
			}
			if w == nil {
				return
			}
			defer w.Close()
			if err := application.WriteCSV(w, current); err != nil {
				u.fail(err)
				return
			}
			u.info("Exported", fmt.Sprintf("Saved %d rows.", len(current.Rows)))
		}, u.win)
		d.SetFileName(fmt.Sprintf("%s-%s.csv", kind.Selected, u.app.Today().Format(domain.DateLayout)))
		d.Show()
	})
	filters := container.NewHBox(widget.NewLabel("Report"), container.NewGridWrap(fyne.NewSize(260, 36), kind),
		widget.NewLabel("From"), container.NewGridWrap(fyne.NewSize(150, 36), from),
		widget.NewLabel("To"), container.NewGridWrap(fyne.NewSize(150, 36), to), export)
	return container.NewBorder(container.NewVBox(u.pageHeader("Reports", runBtn), filters, note), nil, nil, nil, table)
}
