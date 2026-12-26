package application

import (
	"context"
	"encoding/csv"
	"fmt"
	"io"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
	"pharmacy-pos/internal/money"
)

// All reports read the real stored records; nothing is cached or invented.

// Dashboard summarises today for the home screen.
func (a *App) Dashboard(ctx context.Context, token string) (domain.Dashboard, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return domain.Dashboard{}, err
	}
	var d domain.Dashboard
	today := a.today()
	dayFrom, dayTo := a.DayRange(today, today)
	from, to := a.DayRange(today.AddDate(0, 0, -6), today)
	trend, err := repository.DailySales(ctx, a.db, from, to, a.opts.Location)
	if err != nil {
		return d, err
	}
	// Fill days without sales with zero rows so the trend is continuous.
	byDay := map[string]domain.DailySalesRow{}
	for _, r := range trend {
		byDay[r.Date] = r
	}
	for i := 6; i >= 0; i-- {
		day := today.AddDate(0, 0, -i).Format(domain.DateLayout)
		r, ok := byDay[day]
		if !ok {
			r = domain.DailySalesRow{Date: day}
		}
		d.Trend = append(d.Trend, r)
	}
	last := d.Trend[len(d.Trend)-1]
	d.TodaySalesCount, d.TodayTotal, d.TodayRefunds = last.SalesCount, last.Total, last.Refunds

	profit, err := repository.Profit(ctx, a.db, dayFrom, dayTo, today.Format(domain.DateLayout), today.Format(domain.DateLayout))
	if err != nil {
		return d, err
	}
	d.TodayProfit, d.TodayExpenses = profit.GrossProfit, profit.Expenses

	stock, err := repository.StockReport(ctx, a.db, today, false)
	if err != nil {
		return d, err
	}
	for _, r := range stock {
		if r.LowStock() {
			d.LowStockCount++
		}
	}
	settings, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return d, err
	}
	expiredCount, nearCount, err := repository.ExpiryCounts(ctx, a.db, today, settings.NearExpiryDays)
	if err != nil {
		return d, err
	}
	d.NearExpiryBatches, d.ExpiredBatches = nearCount, expiredCount
	d.Recent, err = repository.ListSales(ctx, a.db, repository.SaleFilter{Limit: 10})
	if err != nil {
		return d, err
	}
	d.PaymentBreakdown, err = repository.PaymentBreakdown(ctx, a.db, dayFrom, dayTo)
	if err != nil {
		return d, err
	}
	for _, p := range d.PaymentBreakdown {
		if p.Method == domain.PayCash {
			d.CashSales = p.Amount
		} else {
			d.NonCashSales += p.Amount
		}
	}
	if d.OutstandingCredit, err = repository.OutstandingCredit(ctx, a.db); err != nil {
		return d, err
	}
	if d.SupplierPayable, err = repository.SupplierPayable(ctx, a.db); err != nil {
		return d, err
	}
	if d.TodayCustomerPayments, err = repository.SumCustomerPayments(ctx, a.db, dayFrom, dayTo); err != nil {
		return d, err
	}
	if d.CustomerCount, err = repository.CountCustomers(ctx, a.db); err != nil {
		return d, err
	}
	if d.HeldSalesCount, err = repository.CountHeldSales(ctx, a.db); err != nil {
		return d, err
	}
	if d.TopMedicines, err = repository.SalesByMedicine(ctx, a.db, dayFrom, dayTo); err != nil {
		return d, err
	}
	if len(d.TopMedicines) > 5 {
		d.TopMedicines = d.TopMedicines[:5]
	}
	d.RecentReturns, err = repository.ListReturnsBetween(ctx, a.db, dayFrom, dayTo)
	if err != nil {
		return d, err
	}
	return d, nil
}

func (a *App) reportRange(from, to time.Time) (time.Time, time.Time, error) {
	if to.Before(from) {
		return time.Time{}, time.Time{}, newValidation("the end date is before the start date")
	}
	f, t := a.DayRange(from, to)
	return f, t, nil
}

func (a *App) DailySalesReport(ctx context.Context, token string, from, to time.Time) ([]domain.DailySalesRow, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return repository.DailySales(ctx, a.db, f, t, a.opts.Location)
}

func (a *App) SalesByMedicineReport(ctx context.Context, token string, from, to time.Time) ([]domain.MedicineSalesRow, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return repository.SalesByMedicine(ctx, a.db, f, t)
}

func (a *App) ProfitReport(ctx context.Context, token string, from, to time.Time) (domain.ProfitReport, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return domain.ProfitReport{}, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return domain.ProfitReport{}, err
	}
	return repository.Profit(ctx, a.db, f, t, from.In(a.opts.Location).Format(domain.DateLayout), to.In(a.opts.Location).Format(domain.DateLayout))
}

// PaymentBreakdownReport groups the money received from sales by payment method.
func (a *App) PaymentBreakdownReport(ctx context.Context, token string, from, to time.Time) ([]domain.PaymentMethodRow, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return repository.PaymentBreakdown(ctx, a.db, f, t)
}

func (a *App) StockReport(ctx context.Context, token string, includeArchived bool) ([]domain.StockRow, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	return repository.StockReport(ctx, a.db, a.today(), includeArchived)
}

func (a *App) LowStockReport(ctx context.Context, token string) ([]domain.StockRow, error) {
	rows, err := a.StockReport(ctx, token, false)
	if err != nil {
		return nil, err
	}
	var out []domain.StockRow
	for _, r := range rows {
		if r.LowStock() {
			out = append(out, r)
		}
	}
	return out, nil
}

// ExpiryReport returns batches that have expired and batches expiring soon.
func (a *App) ExpiryReport(ctx context.Context, token string) (expired, near []domain.Batch, err error) {
	if _, err = a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return
	}
	settings, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return
	}
	expired, err = repository.ListBatches(ctx, a.db, repository.BatchFilter{ExpiredOnly: true, Today: a.today(), NoLimit: true})
	if err != nil {
		return
	}
	near, err = repository.ListBatches(ctx, a.db, repository.BatchFilter{NearExpiryDays: settings.NearExpiryDays, Today: a.today(), NoLimit: true})
	return
}

func (a *App) StockMovementReport(ctx context.Context, token string, from, to time.Time, medicineID int64) ([]domain.StockMovement, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return repository.ListMovements(ctx, a.db, repository.MovementFilter{From: f, To: t, MedicineID: medicineID, NoLimit: true})
}

// BatchMovements returns the full immutable movement history of a single batch.
func (a *App) BatchMovements(ctx context.Context, token string, batchID int64) ([]domain.StockMovement, error) {
	if _, err := a.authorize(ctx, token, domain.PermInventoryView); err != nil {
		return nil, err
	}
	return repository.ListMovements(ctx, a.db, repository.MovementFilter{BatchID: batchID, NoLimit: true})
}

func (a *App) PurchaseHistoryReport(ctx context.Context, token string, from, to time.Time) ([]domain.Purchase, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	if to.Before(from) {
		return nil, newValidation("the end date is before the start date")
	}
	return repository.ListPurchases(ctx, a.db, repository.PurchaseFilter{From: from, To: to, NoLimit: true})
}

// SalesHistoryReport lists sales in a date range (admins: all, cashiers: own).
func (a *App) SalesHistoryReport(ctx context.Context, token string, from, to time.Time, search string) ([]domain.Sale, error) {
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return a.ListSales(ctx, token, repository.SaleFilter{From: f, To: t, Search: search, NoLimit: true})
}

// PurchaseReturnsReport lists supplier returns in a date range for reporting.
func (a *App) PurchaseReturnsReport(ctx context.Context, token string, from, to time.Time) ([]domain.PurchaseReturn, error) {
	if _, err := a.authorize(ctx, token, domain.PermReportsView); err != nil {
		return nil, err
	}
	f, t, err := a.reportRange(from, to)
	if err != nil {
		return nil, err
	}
	return repository.ListPurchaseReturns(ctx, a.db, repository.PurchaseReturnFilter{From: f, To: t, NoLimit: true})
}

// AuditLog returns recent audit records (admin only).
func (a *App) AuditLog(ctx context.Context, token string, f repository.AuditFilter) ([]domain.AuditLog, error) {
	if _, err := a.authorize(ctx, token, domain.PermAuditView); err != nil {
		return nil, err
	}
	return repository.ListAudit(ctx, a.db, f)
}

// ---- tables and CSV --------------------------------------------------------

// Table is a generic grid used for on-screen reports and CSV export.
type Table struct {
	Title   string
	Columns []string
	Rows    [][]string
}

func qty(n int64) string { return fmt.Sprintf("%d", n) }

func DailySalesTable(rows []domain.DailySalesRow) Table {
	t := Table{Title: "Daily sales", Columns: []string{"Date", "Sales", "Subtotal", "Discount", "Tax", "Total", "Refunds", "Net"}}
	var tot domain.DailySalesRow
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Date, qty(r.SalesCount), r.Subtotal.String(), r.Discount.String(), r.Tax.String(), r.Total.String(), r.Refunds.String(), r.Net.String()})
		tot.SalesCount += r.SalesCount
		tot.Subtotal += r.Subtotal
		tot.Discount += r.Discount
		tot.Tax += r.Tax
		tot.Total += r.Total
		tot.Refunds += r.Refunds
		tot.Net += r.Net
	}
	if len(rows) > 0 {
		t.Rows = append(t.Rows, []string{"TOTAL", qty(tot.SalesCount), tot.Subtotal.String(), tot.Discount.String(), tot.Tax.String(), tot.Total.String(), tot.Refunds.String(), tot.Net.String()})
	}
	return t
}

func SalesHistoryTable(sales []domain.Sale, loc *time.Location) Table {
	t := Table{Title: "Sales history", Columns: []string{"Receipt", "Date/time", "Cashier", "Customer", "Status", "Payment status", "Subtotal", "Discount", "Tax", "Total", "Paid", "Due"}}
	for _, s := range sales {
		customer := s.CustomerName
		if customer == "" {
			customer = "Walk-in"
		}
		t.Rows = append(t.Rows, []string{s.ReceiptNumber, s.CreatedAt.In(loc).Format("2006-01-02 15:04"), s.CashierName,
			customer, string(s.Status), string(s.PaymentStatus), s.Subtotal.String(), s.Discount.String(), s.Tax.String(),
			s.Total.String(), s.AmountPaid.String(), s.DueAmount.String()})
	}
	return t
}

func SalesByMedicineTable(rows []domain.MedicineSalesRow) Table {
	t := Table{Title: "Sales by medicine", Columns: []string{"Medicine", "Strength", "Units sold", "Units returned", "Revenue at selling price", "Cost of net units"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Name, r.Strength, qty(r.UnitsSold), qty(r.UnitsReturned), r.GrossRevenue.String(), r.CostOfNetUnits.String()})
	}
	return t
}

func StockTable(rows []domain.StockRow) Table {
	t := Table{Title: "Stock on hand", Columns: []string{"Medicine", "Strength", "Form", "Sellable", "Quarantine", "Expired", "Recalled", "Reorder at", "Value at cost", "Sellable value at price"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Name, r.Strength, r.DosageForm, qty(r.SellableQty), qty(r.QuarantineQty), qty(r.ExpiredQty),
			qty(r.RecalledQty), qty(r.ReorderThreshold), r.ValueAtCost.String(), r.ValueAtPrice.String()})
	}
	return t
}

func LowStockTable(rows []domain.StockRow) Table {
	t := Table{Title: "Low-stock medicines", Columns: []string{"Medicine", "Strength", "Sellable", "Reorder at", "Unit"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Name, r.Strength, qty(r.SellableQty), qty(r.ReorderThreshold), r.StockUnit})
	}
	return t
}

func BatchesTable(title string, batches []domain.Batch) Table {
	t := Table{Title: title, Columns: []string{"Medicine", "Batch", "Expiry", "Qty", "Status", "Cost", "Price"}}
	for _, b := range batches {
		t.Rows = append(t.Rows, []string{b.MedicineName, b.BatchNo, b.ExpiryDate.Format(domain.DateLayout), qty(b.Quantity), string(b.Status), b.UnitCost.String(), b.UnitPrice.String()})
	}
	return t
}

func PurchasesTable(ps []domain.Purchase) Table {
	t := Table{Title: "Purchase history", Columns: []string{"Purchase", "Date", "Supplier", "Invoice", "Status", "Total", "Returned", "Paid", "Balance", "Payment"}}
	for _, p := range ps {
		t.Rows = append(t.Rows, []string{p.PurchaseNumber, p.PurchaseDate.Format(domain.DateLayout), p.SupplierName, p.InvoiceNumber,
			string(p.Status), p.Total.String(), p.ReturnedAmount.String(), p.AmountPaid.String(), p.Balance().String(), string(p.PaymentStatus)})
	}
	return t
}

func MovementsTable(ms []domain.StockMovement, loc *time.Location) Table {
	t := Table{Title: "Stock movements", Columns: []string{"When", "Medicine", "Batch", "Type", "Change", "After", "Reason", "User"}}
	for _, m := range ms {
		t.Rows = append(t.Rows, []string{m.CreatedAt.In(loc).Format("2006-01-02 15:04"), m.MedicineName, m.BatchNo, string(m.Kind),
			fmt.Sprintf("%+d", m.QuantityDelta), qty(m.QuantityAfter), m.Reason, m.Username})
	}
	return t
}

func ProfitTable(p domain.ProfitReport) Table {
	t := Table{Title: "Estimated gross profit", Columns: []string{"Item", "Amount"}}
	add := func(k string, v money.Money) { t.Rows = append(t.Rows, []string{k, v.String()}) }
	t.Rows = append(t.Rows, []string{"Number of sales", qty(p.SalesCount)})
	add("Gross sales (at selling price)", p.GrossSales)
	add("Less: discounts", p.Discounts)
	add("Less: refunds (excluding tax)", p.RefundsNet)
	add("Net sales revenue (excluding tax)", p.NetRevenue)
	add("Less: recorded cost of goods sold", p.CostOfGoodsSold)
	add("ESTIMATED GROSS PROFIT", p.GrossProfit)
	add("Tax collected (not revenue)", p.TaxCollected)
	add("Cash received from sales", p.CashReceived)
	add("Non-cash payments recorded", p.NonCashReceived)
	add("Refunds paid (including tax)", p.RefundsTotal)
	add("Operating expenses", p.Expenses)
	add("ESTIMATED NET PROFIT (after expenses)", p.NetProfit)
	return t
}

func CustomerBalancesTable(customers []domain.Customer) Table {
	t := Table{Title: "Customer balances", Columns: []string{"Customer", "Phone", "Credit limit", "Outstanding", "Available", "Last sale"}}
	for _, c := range customers {
		last := "never"
		if !c.LastSaleAt.IsZero() {
			last = c.LastSaleAt.Format(domain.DateLayout)
		}
		t.Rows = append(t.Rows, []string{c.Name, c.Phone, c.CreditLimit.String(), c.Outstanding.String(), c.AvailableCredit().String(), last})
	}
	return t
}

func SupplierBalancesTable(rows []domain.SupplierBalanceRow) Table {
	t := Table{Title: "Supplier balances", Columns: []string{"Supplier", "Purchases", "Returns", "Paid", "Balance"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.Name, r.Purchases.String(), r.Returns.String(), r.Paid.String(), r.Balance.String()})
	}
	return t
}

func ExpensesTable(rows []domain.Expense) Table {
	t := Table{Title: "Expenses", Columns: []string{"Date", "Category", "Description", "Amount", "Method", "Reference", "Recorded by"}}
	for _, e := range rows {
		t.Rows = append(t.Rows, []string{e.ExpenseDate.Format(domain.DateLayout), e.Category, e.Description, e.Amount.String(),
			string(e.PaymentMethod), e.Reference, e.CreatedByName})
	}
	return t
}

func PaymentBreakdownTable(rows []domain.PaymentMethodRow) Table {
	t := Table{Title: "Payments by method", Columns: []string{"Method", "Payments", "Amount"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{string(r.Method), qty(r.Count), r.Amount.String()})
	}
	return t
}

func PurchaseReturnsTable(rows []domain.PurchaseReturn, loc *time.Location) Table {
	t := Table{Title: "Supplier returns", Columns: []string{"Return", "When", "Purchase", "Supplier", "Amount", "Method", "Reference", "Reason"}}
	for _, r := range rows {
		t.Rows = append(t.Rows, []string{r.ReturnNumber, r.CreatedAt.In(loc).Format("2006-01-02 15:04"), r.PurchaseNumber,
			r.SupplierName, r.RefundAmount.String(), r.RefundMethod, r.Reference, r.Reason})
	}
	return t
}

func AuditTable(logs []domain.AuditLog, loc *time.Location) Table {
	t := Table{Title: "Audit log", Columns: []string{"When", "User", "Action", "Entity", "Details"}}
	for _, l := range logs {
		t.Rows = append(t.Rows, []string{l.CreatedAt.In(loc).Format("2006-01-02 15:04:05"), l.Username, l.Action,
			fmt.Sprintf("%s #%d", l.EntityType, l.EntityID), l.Details})
	}
	return t
}

// WriteCSV writes a table as CSV. Cells that start with =, +, -, @, tab or CR
// are prefixed with an apostrophe so spreadsheet programs do not run them as
// formulas (CSV injection).
func WriteCSV(w io.Writer, t Table) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(t.Columns); err != nil {
		return err
	}
	for _, row := range t.Rows {
		out := make([]string, len(row))
		for i, c := range row {
			if strings.HasPrefix(c, "=") || strings.HasPrefix(c, "+") || strings.HasPrefix(c, "@") ||
				strings.HasPrefix(c, "\t") || strings.HasPrefix(c, "\r") ||
				(strings.HasPrefix(c, "-") && !isPlainNumber(c)) {
				c = "'" + c
			}
			out[i] = c
		}
		if err := cw.Write(out); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func isPlainNumber(s string) bool {
	if len(s) < 2 {
		return false
	}
	for _, r := range s[1:] {
		if (r < '0' || r > '9') && r != '.' && r != ',' {
			return false
		}
	}
	return true
}
