package repository

import (
	"context"
	"database/sql"
	"sort"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// DailySales groups sales and refunds by local calendar day using `loc` so
// DST transitions never place a sale on the wrong day. Refunds are counted on
// the day they were given, not the day of the original sale.
func DailySales(ctx context.Context, q DBTX, from, to time.Time, loc *time.Location) ([]domain.DailySalesRow, error) {
	if loc == nil {
		loc = time.UTC
	}
	byDay := map[string]*domain.DailySalesRow{}
	bucket := func(day string) *domain.DailySalesRow {
		r, ok := byDay[day]
		if !ok {
			r = &domain.DailySalesRow{Date: day}
			byDay[day] = r
		}
		return r
	}
	rows, err := q.QueryContext(ctx, `SELECT created_at, subtotal, discount, tax, total
		FROM sales WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to))
	if err != nil {
		return nil, mapErr(err, "daily sales")
	}
	for rows.Next() {
		var created string
		var sub, disc, tax, total int64
		if err := rows.Scan(&created, &sub, &disc, &tax, &total); err != nil {
			rows.Close()
			return nil, mapErr(err, "daily sales")
		}
		day := parseTS(created).In(loc).Format(domain.DateLayout)
		d := bucket(day)
		d.SalesCount++
		d.Subtotal += money.Money(sub)
		d.Discount += money.Money(disc)
		d.Tax += money.Money(tax)
		d.Total += money.Money(total)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, mapErr(err, "daily sales")
	}
	rows.Close()

	rrows, err := q.QueryContext(ctx, `SELECT created_at, refund_amount
		FROM returns WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to))
	if err != nil {
		return nil, mapErr(err, "daily sales refunds")
	}
	defer rrows.Close()
	for rrows.Next() {
		var created string
		var ref int64
		if err := rrows.Scan(&created, &ref); err != nil {
			return nil, mapErr(err, "daily sales refunds")
		}
		day := parseTS(created).In(loc).Format(domain.DateLayout)
		bucket(day).Refunds += money.Money(ref)
	}
	if err := rrows.Err(); err != nil {
		return nil, mapErr(err, "daily sales refunds")
	}
	out := make([]domain.DailySalesRow, 0, len(byDay))
	for _, d := range byDay {
		d.Net = d.Total - d.Refunds
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

// SalesByMedicine summarises units and revenue per medicine for sales in the range.
func SalesByMedicine(ctx context.Context, q DBTX, from, to time.Time) ([]domain.MedicineSalesRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT m.id, m.name, m.strength, SUM(i.quantity), SUM(i.returned_quantity),
		SUM(i.line_total), SUM((i.quantity - i.returned_quantity) * i.unit_cost)
		FROM sale_items i JOIN sales s ON s.id = i.sale_id JOIN medicines m ON m.id = i.medicine_id
		WHERE s.created_at >= ? AND s.created_at < ?
		GROUP BY m.id ORDER BY SUM(i.line_total) DESC`, ts(from), ts(to))
	if err != nil {
		return nil, mapErr(err, "sales by medicine")
	}
	defer rows.Close()
	var out []domain.MedicineSalesRow
	for rows.Next() {
		var r domain.MedicineSalesRow
		var rev, cost int64
		if err := rows.Scan(&r.MedicineID, &r.Name, &r.Strength, &r.UnitsSold, &r.UnitsReturned, &rev, &cost); err != nil {
			return nil, mapErr(err, "sales by medicine")
		}
		r.GrossRevenue, r.CostOfNetUnits = money.Money(rev), money.Money(cost)
		out = append(out, r)
	}
	return out, rows.Err()
}

// StockReport returns one row per medicine with stock split by state.
func StockReport(ctx context.Context, q DBTX, today time.Time, includeArchived bool) ([]domain.StockRow, error) {
	d := dateStr(today)
	query := `SELECT m.id, m.name, m.strength, m.dosage_form, m.stock_unit, m.reorder_threshold,
		COALESCE(SUM(CASE WHEN b.status='available' AND b.expiry_date >= ? THEN b.quantity END), 0),
		COALESCE(SUM(CASE WHEN b.status='quarantine' THEN b.quantity END), 0),
		COALESCE(SUM(CASE WHEN b.status='available' AND b.expiry_date < ? THEN b.quantity END), 0),
		COALESCE(SUM(CASE WHEN b.status='recalled' THEN b.quantity END), 0),
		COALESCE(SUM(b.quantity * b.unit_cost), 0),
		COALESCE(SUM(CASE WHEN b.status='available' AND b.expiry_date >= ? THEN b.quantity * b.unit_price END), 0)
		FROM medicines m LEFT JOIN batches b ON b.medicine_id = m.id`
	if !includeArchived {
		query += ` WHERE m.active = 1`
	}
	query += ` GROUP BY m.id ORDER BY m.name COLLATE NOCASE`
	rows, err := q.QueryContext(ctx, query, d, d, d)
	if err != nil {
		return nil, mapErr(err, "stock report")
	}
	defer rows.Close()
	var out []domain.StockRow
	for rows.Next() {
		var r domain.StockRow
		var cost, price int64
		if err := rows.Scan(&r.MedicineID, &r.Name, &r.Strength, &r.DosageForm, &r.StockUnit, &r.ReorderThreshold,
			&r.SellableQty, &r.QuarantineQty, &r.ExpiredQty, &r.RecalledQty, &cost, &price); err != nil {
			return nil, mapErr(err, "stock report")
		}
		r.ValueAtCost, r.ValueAtPrice = money.Money(cost), money.Money(price)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Profit computes the estimated gross profit for activity in [from, to).
// Sales are counted on the sale date and refunds on the refund date, so a
// period's profit is not distorted by returns that happen later.
func Profit(ctx context.Context, q DBTX, from, to time.Time, fromDate, toDate string) (domain.ProfitReport, error) {
	var p domain.ProfitReport
	var gross, disc, tax, total int64
	if err := q.QueryRowContext(ctx, `SELECT COUNT(*), COALESCE(SUM(subtotal),0), COALESCE(SUM(discount),0),
		COALESCE(SUM(tax),0), COALESCE(SUM(total),0) FROM sales WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to)).
		Scan(&p.SalesCount, &gross, &disc, &tax, &total); err != nil {
		return p, mapErr(err, "profit report")
	}
	var ref, refNet sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT SUM(refund_amount), SUM(refund_net_amount) FROM returns
		WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&ref, &refNet); err != nil {
		return p, mapErr(err, "profit report")
	}
	var soldCost, returnedCost sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT SUM(i.quantity * i.unit_cost) FROM sale_items i
		JOIN sales s ON s.id = i.sale_id WHERE s.created_at >= ? AND s.created_at < ?`, ts(from), ts(to)).Scan(&soldCost); err != nil {
		return p, mapErr(err, "profit report")
	}
	if err := q.QueryRowContext(ctx, `SELECT SUM(ri.quantity * si.unit_cost) FROM return_items ri
		JOIN returns r ON r.id = ri.return_id JOIN sale_items si ON si.id = ri.sale_item_id
		WHERE r.created_at >= ? AND r.created_at < ?`, ts(from), ts(to)).Scan(&returnedCost); err != nil {
		return p, mapErr(err, "profit report")
	}
	var cash, other, expenses sql.NullInt64
	if err := q.QueryRowContext(ctx, `SELECT
		SUM(CASE WHEN method='cash' THEN amount END),
		SUM(CASE WHEN method<>'cash' THEN amount END)
		FROM (
			SELECT method, amount FROM payments WHERE created_at >= ? AND created_at < ?
			UNION ALL
			SELECT method, amount FROM customer_payments WHERE created_at >= ? AND created_at < ?
		)`, ts(from), ts(to), ts(from), ts(to)).Scan(&cash, &other); err != nil {
		return p, mapErr(err, "profit report")
	}
	if err := q.QueryRowContext(ctx, `SELECT SUM(amount) FROM expenses WHERE expense_date >= ? AND expense_date <= ?`,
		fromDate, toDate).Scan(&expenses); err != nil {
		return p, mapErr(err, "profit report")
	}
	p.GrossSales, p.Discounts, p.TaxCollected, p.TotalCharged = money.Money(gross), money.Money(disc), money.Money(tax), money.Money(total)
	p.RefundsTotal, p.RefundsNet = money.Money(ref.Int64), money.Money(refNet.Int64)
	p.NetRevenue = p.GrossSales - p.Discounts - p.RefundsNet
	p.CostOfGoodsSold = money.Money(soldCost.Int64) - money.Money(returnedCost.Int64)
	p.GrossProfit = p.NetRevenue - p.CostOfGoodsSold
	p.CashReceived, p.NonCashReceived = money.Money(cash.Int64), money.Money(other.Int64)
	p.Expenses = money.Money(expenses.Int64)
	p.NetProfit = p.GrossProfit - p.Expenses
	return p, nil
}

// PaymentBreakdown groups all money actually collected in [from, to) by method
// (point-of-sale payments plus customer account payments).
func PaymentBreakdown(ctx context.Context, q DBTX, from, to time.Time) ([]domain.PaymentMethodRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT method, COUNT(*), COALESCE(SUM(amount), 0)
		FROM (
			SELECT method, amount FROM payments WHERE created_at >= ? AND created_at < ?
			UNION ALL
			SELECT method, amount FROM customer_payments WHERE created_at >= ? AND created_at < ?
		) GROUP BY method ORDER BY SUM(amount) DESC`, ts(from), ts(to), ts(from), ts(to))
	if err != nil {
		return nil, mapErr(err, "payment breakdown")
	}
	defer rows.Close()
	var out []domain.PaymentMethodRow
	for rows.Next() {
		var r domain.PaymentMethodRow
		var method string
		var amount int64
		if err := rows.Scan(&method, &r.Count, &amount); err != nil {
			return nil, mapErr(err, "payment breakdown")
		}
		r.Method, r.Amount = domain.PaymentMethod(method), money.Money(amount)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SupplierBalances returns what is still owed to each supplier.
func SupplierBalances(ctx context.Context, q DBTX) ([]domain.SupplierBalanceRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT s.id, s.name,
		COALESCE(SUM(CASE WHEN p.status = 'received' THEN p.total END), 0),
		COALESCE(SUM(CASE WHEN p.status = 'received' THEN p.amount_paid END), 0),
		COALESCE(SUM(CASE WHEN p.status = 'received' THEN p.returned_amount END), 0)
		FROM suppliers s LEFT JOIN purchases p ON p.supplier_id = s.id AND p.status <> 'cancelled'
		GROUP BY s.id ORDER BY s.name COLLATE NOCASE`)
	if err != nil {
		return nil, mapErr(err, "supplier balances")
	}
	defer rows.Close()
	var out []domain.SupplierBalanceRow
	for rows.Next() {
		var r domain.SupplierBalanceRow
		var purchases, paid, returns int64
		if err := rows.Scan(&r.SupplierID, &r.Name, &purchases, &paid, &returns); err != nil {
			return nil, mapErr(err, "supplier balances")
		}
		r.Purchases, r.Paid, r.Returns = money.Money(purchases), money.Money(paid), money.Money(returns)
		r.Balance = r.Purchases - r.Returns - r.Paid
		out = append(out, r)
	}
	return out, rows.Err()
}

// OutstandingCredit is the total unpaid balance across all customer accounts.
func OutstandingCredit(ctx context.Context, q DBTX) (money.Money, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(due_amount), 0) FROM sales WHERE status <> 'cancelled'`).Scan(&n)
	return money.Money(n), mapErr(err, "outstanding credit")
}

// SupplierPayable is the total still owed to suppliers.
func SupplierPayable(ctx context.Context, q DBTX) (money.Money, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(total - returned_amount - amount_paid), 0)
		FROM purchases WHERE status = 'received' AND total - returned_amount - amount_paid > 0`).Scan(&n)
	return money.Money(n), mapErr(err, "supplier payable")
}
