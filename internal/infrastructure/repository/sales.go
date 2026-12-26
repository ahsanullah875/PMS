package repository

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

// InsertSale writes the sale header, its items and its payment rows.
func InsertSale(ctx context.Context, q DBTX, s *domain.Sale) error {
	res, err := q.ExecContext(ctx, `INSERT INTO sales (receipt_number, submission_id, cashier_id, customer_id, status, subtotal,
		discount, tax, total, amount_paid, due_amount, payment_status, notes, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, s.ReceiptNumber, s.SubmissionID, s.CashierID, nullID(s.CustomerID),
		string(s.Status), int64(s.Subtotal), int64(s.Discount), int64(s.Tax), int64(s.Total), int64(s.AmountPaid),
		int64(s.DueAmount), string(s.PaymentStatus), s.Notes, ts(s.CreatedAt))
	if err != nil {
		return mapErr(err, "save sale")
	}
	s.ID, _ = res.LastInsertId()
	for i := range s.Items {
		it := &s.Items[i]
		r, err := q.ExecContext(ctx, `INSERT INTO sale_items (sale_id, medicine_id, batch_id, quantity, unit_price, unit_cost, line_total)
			VALUES (?,?,?,?,?,?,?)`, s.ID, it.MedicineID, it.BatchID, it.Quantity, int64(it.UnitPrice), int64(it.UnitCost), int64(it.LineTotal))
		if err != nil {
			return mapErr(err, "save sale item")
		}
		it.ID, _ = r.LastInsertId()
		it.SaleID = s.ID
	}
	payments := s.Payments
	if len(payments) == 0 && s.Payment.Method != "" {
		payments = []domain.Payment{s.Payment}
	}
	for i := range payments {
		p := &payments[i]
		r, err := q.ExecContext(ctx, `INSERT INTO payments (sale_id, method, amount, tendered, change_given, reference, notes, cash_session_id, created_at)
			VALUES (?,?,?,?,?,?,?,?,?)`, s.ID, string(p.Method), int64(p.Amount), int64(p.Tendered), int64(p.Change),
			p.Reference, p.Notes, nullID(p.CashSessionID), ts(s.CreatedAt))
		if err != nil {
			return mapErr(err, "save payment")
		}
		p.ID, p.SaleID, p.CreatedAt = lastID(r), s.ID, s.CreatedAt
	}
	if len(payments) > 0 {
		s.Payment = payments[0]
		s.Payments = payments
	}
	return nil
}

func lastID(r interface{ LastInsertId() (int64, error) }) int64 {
	id, _ := r.LastInsertId()
	return id
}

const saleSelect = `SELECT s.id, s.receipt_number, s.submission_id, s.cashier_id, u.username,
	COALESCE(s.customer_id, 0), COALESCE(c.name, ''), s.status, s.subtotal, s.discount, s.tax, s.total,
	s.amount_paid, s.due_amount, s.payment_status, s.notes, s.created_at,
	COALESCE(p.method, ''), COALESCE(p.amount, 0), COALESCE(p.tendered, 0), COALESCE(p.change_given, 0)
	FROM sales s JOIN users u ON u.id = s.cashier_id
	LEFT JOIN customers c ON c.id = s.customer_id
	LEFT JOIN payments p ON p.id = (SELECT id FROM payments WHERE sale_id = s.id ORDER BY id LIMIT 1)`

func scanSale(r interface{ Scan(...any) error }) (domain.Sale, error) {
	var s domain.Sale
	var status, payStatus, created, method string
	var sub, disc, tax, total, paid, due, pamt, tender, change int64
	err := r.Scan(&s.ID, &s.ReceiptNumber, &s.SubmissionID, &s.CashierID, &s.CashierName,
		&s.CustomerID, &s.CustomerName, &status, &sub, &disc, &tax, &total, &paid, &due, &payStatus,
		&s.Notes, &created, &method, &pamt, &tender, &change)
	s.Status = domain.SaleStatus(status)
	s.PaymentStatus = domain.SalePaymentStatus(payStatus)
	s.Subtotal, s.Discount, s.Tax, s.Total = money.Money(sub), money.Money(disc), money.Money(tax), money.Money(total)
	s.AmountPaid, s.DueAmount = money.Money(paid), money.Money(due)
	s.CreatedAt = parseTS(created)
	s.Payment = domain.Payment{SaleID: s.ID, Method: domain.PaymentMethod(method), Amount: money.Money(pamt),
		Tendered: money.Money(tender), Change: money.Money(change), CreatedAt: s.CreatedAt}
	return s, err
}

func loadSaleItems(ctx context.Context, q DBTX, saleID int64) ([]domain.SaleItem, error) {
	rows, err := q.QueryContext(ctx, `SELECT i.id, i.sale_id, i.medicine_id, i.batch_id, i.quantity, i.unit_price, i.unit_cost, i.line_total,
		i.returned_quantity, m.name, b.batch_no, b.expiry_date
		FROM sale_items i JOIN medicines m ON m.id = i.medicine_id JOIN batches b ON b.id = i.batch_id
		WHERE i.sale_id = ? ORDER BY i.id`, saleID)
	if err != nil {
		return nil, mapErr(err, "sale items")
	}
	defer rows.Close()
	var out []domain.SaleItem
	for rows.Next() {
		var it domain.SaleItem
		var price, cost, line int64
		var expiry string
		if err := rows.Scan(&it.ID, &it.SaleID, &it.MedicineID, &it.BatchID, &it.Quantity, &price, &cost, &line,
			&it.ReturnedQuantity, &it.MedicineName, &it.BatchNo, &expiry); err != nil {
			return nil, mapErr(err, "sale items")
		}
		it.UnitPrice, it.UnitCost, it.LineTotal = money.Money(price), money.Money(cost), money.Money(line)
		it.ExpiryDate = parseDate(expiry)
		out = append(out, it)
	}
	return out, rows.Err()
}

// GetSale loads a sale with its items and all payment rows.
func GetSale(ctx context.Context, q DBTX, id int64) (domain.Sale, error) {
	s, err := scanSale(q.QueryRowContext(ctx, saleSelect+` WHERE s.id = ?`, id))
	if err != nil {
		return s, mapErr(err, "sale")
	}
	s.Items, err = loadSaleItems(ctx, q, id)
	if err != nil {
		return s, err
	}
	s.Payments, err = loadSalePayments(ctx, q, id)
	if len(s.Payments) > 0 {
		s.Payment = s.Payments[0]
	}
	return s, err
}

func loadSalePayments(ctx context.Context, q DBTX, saleID int64) ([]domain.Payment, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, sale_id, method, amount, tendered, change_given, reference, notes, created_at
		FROM payments WHERE sale_id = ? ORDER BY id`, saleID)
	if err != nil {
		return nil, mapErr(err, "sale payments")
	}
	defer rows.Close()
	var out []domain.Payment
	for rows.Next() {
		var p domain.Payment
		var method, created string
		var amount, tendered, change int64
		if err := rows.Scan(&p.ID, &p.SaleID, &method, &amount, &tendered, &change, &p.Reference, &p.Notes, &created); err != nil {
			return nil, mapErr(err, "sale payments")
		}
		p.Method, p.Amount, p.Tendered, p.Change = domain.PaymentMethod(method), money.Money(amount), money.Money(tendered), money.Money(change)
		p.CreatedAt = parseTS(created)
		out = append(out, p)
	}
	return out, rows.Err()
}

func GetSaleBySubmissionID(ctx context.Context, q DBTX, submissionID string) (domain.Sale, error) {
	var id int64
	if err := q.QueryRowContext(ctx, `SELECT id FROM sales WHERE submission_id = ?`, submissionID).Scan(&id); err != nil {
		return domain.Sale{}, mapErr(err, "sale")
	}
	return GetSale(ctx, q, id)
}

func GetSaleByReceipt(ctx context.Context, q DBTX, receipt string) (domain.Sale, error) {
	var id int64
	if err := q.QueryRowContext(ctx, `SELECT id FROM sales WHERE receipt_number = ?`, strings.TrimSpace(receipt)).Scan(&id); err != nil {
		return domain.Sale{}, mapErr(err, "sale with that receipt number")
	}
	return GetSale(ctx, q, id)
}

type SaleFilter struct {
	From, To  time.Time // instants; From inclusive, To exclusive; zero = unbounded
	CashierID int64
	Search    string // receipt number contains
	Status    domain.SaleStatus
	Limit     int
	NoLimit   bool
}

// ListSales returns sale headers (without items), newest first.
func ListSales(ctx context.Context, q DBTX, f SaleFilter) ([]domain.Sale, error) {
	query := saleSelect + ` WHERE 1=1`
	var args []any
	if !f.From.IsZero() {
		query += ` AND s.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND s.created_at < ?`
		args = append(args, ts(f.To))
	}
	if f.CashierID > 0 {
		query += ` AND s.cashier_id = ?`
		args = append(args, f.CashierID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		query += ` AND s.receipt_number LIKE ? ESCAPE '\'`
		args = append(args, likePattern(s))
	}
	if f.Status != "" {
		query += ` AND s.status = ?`
		args = append(args, string(f.Status))
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 1000
		}
		query += ` ORDER BY s.id DESC LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY s.id DESC`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list sales")
	}
	defer rows.Close()
	var out []domain.Sale
	for rows.Next() {
		s, err := scanSale(rows)
		if err != nil {
			return nil, mapErr(err, "list sales")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func UpdateSaleStatus(ctx context.Context, q DBTX, id int64, status domain.SaleStatus) error {
	res, err := q.ExecContext(ctx, `UPDATE sales SET status = ? WHERE id = ?`, string(status), id)
	return affected(res, err, "update sale status")
}

// UpdateSalePayment keeps the paid/due split and payment status in sync after
// a customer payment or a credit note.
func UpdateSalePayment(ctx context.Context, q DBTX, id int64, paid, due money.Money, status domain.SalePaymentStatus) error {
	res, err := q.ExecContext(ctx, `UPDATE sales SET amount_paid = ?, due_amount = ?, payment_status = ? WHERE id = ?`,
		int64(paid), int64(due), string(status), id)
	return affected(res, err, "update sale payment")
}

// AddReturnedQuantity increases how many units of a sale line were returned.
// The WHERE clause refuses to return more than was sold.
func AddReturnedQuantity(ctx context.Context, q DBTX, saleItemID, qty int64) error {
	res, err := q.ExecContext(ctx, `UPDATE sale_items SET returned_quantity = returned_quantity + ?
		WHERE id = ? AND returned_quantity + ? <= quantity`, qty, saleItemID, qty)
	if err != nil {
		return mapErr(err, "record returned quantity")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: cannot return more units than were sold", domain.ErrConflict)
	}
	return nil
}

// ---- returns ---------------------------------------------------------------

func InsertReturn(ctx context.Context, q DBTX, r *domain.Return, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO returns (return_number, sale_id, kind, reason, refund_method, refund_amount,
		refund_net_amount, credit_applied, cash_refund, cash_session_id, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ReturnNumber, r.SaleID, r.Kind, r.Reason, string(r.RefundMethod), int64(r.RefundAmount), int64(r.RefundNetAmount),
		int64(r.CreditApplied), int64(r.CashRefund), nullID(r.CashSessionID), r.CreatedBy, ts(now))
	if err != nil {
		return mapErr(err, "save return")
	}
	r.ID, _ = res.LastInsertId()
	r.CreatedAt = now
	for i := range r.Items {
		it := &r.Items[i]
		rr, err := q.ExecContext(ctx, `INSERT INTO return_items (return_id, sale_item_id, quantity, quarantine_batch_id) VALUES (?,?,?,?)`,
			r.ID, it.SaleItemID, it.Quantity, nullID(it.QuarantineBatchID))
		if err != nil {
			return mapErr(err, "save return item")
		}
		it.ID, _ = rr.LastInsertId()
		it.ReturnID = r.ID
	}
	return nil
}

func ListReturnsForSale(ctx context.Context, q DBTX, saleID int64) ([]domain.Return, error) {
	return listReturns(ctx, q, ` WHERE r.sale_id = ?`, []any{saleID})
}

func ListReturnsBetween(ctx context.Context, q DBTX, from, to time.Time) ([]domain.Return, error) {
	return listReturns(ctx, q, ` WHERE r.created_at >= ? AND r.created_at < ?`, []any{ts(from), ts(to)})
}

func listReturns(ctx context.Context, q DBTX, where string, args []any) ([]domain.Return, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.return_number, r.sale_id, s.receipt_number, r.kind, r.reason, r.refund_method,
		r.refund_amount, r.refund_net_amount, r.credit_applied, r.cash_refund, r.created_by, r.created_at
		FROM returns r JOIN sales s ON s.id = r.sale_id`+where+` ORDER BY r.id DESC`, args...)
	if err != nil {
		return nil, mapErr(err, "list returns")
	}
	defer rows.Close()
	var out []domain.Return
	for rows.Next() {
		var r domain.Return
		var method, created string
		var amt, net, credit, cash int64
		if err := rows.Scan(&r.ID, &r.ReturnNumber, &r.SaleID, &r.ReceiptNumber, &r.Kind, &r.Reason, &method, &amt, &net,
			&credit, &cash, &r.CreatedBy, &created); err != nil {
			return nil, mapErr(err, "list returns")
		}
		r.RefundMethod, r.RefundAmount, r.RefundNetAmount = domain.PaymentMethod(method), money.Money(amt), money.Money(net)
		r.CreditApplied, r.CashRefund = money.Money(credit), money.Money(cash)
		r.CreatedAt = parseTS(created)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SumRefunds is the total already refunded for a sale (both columns).
func SumRefunds(ctx context.Context, q DBTX, saleID int64) (gross, net money.Money, err error) {
	var g, n sql.NullInt64
	err = q.QueryRowContext(ctx, `SELECT SUM(refund_amount), SUM(refund_net_amount) FROM returns WHERE sale_id = ?`, saleID).Scan(&g, &n)
	return money.Money(g.Int64), money.Money(n.Int64), mapErr(err, "sum refunds")
}

// InsertReturnItem records one returned line and the quarantine batch created for it.
func InsertReturnItem(ctx context.Context, q DBTX, it *domain.ReturnItem) error {
	res, err := q.ExecContext(ctx, `INSERT INTO return_items (return_id, sale_item_id, quantity, quarantine_batch_id) VALUES (?,?,?,?)`,
		it.ReturnID, it.SaleItemID, it.Quantity, nullID(it.QuarantineBatchID))
	if err != nil {
		return mapErr(err, "save return item")
	}
	it.ID, _ = res.LastInsertId()
	return nil
}
