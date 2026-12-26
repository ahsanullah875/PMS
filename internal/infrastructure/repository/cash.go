package repository

import (
	"context"
	"database/sql"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const cashSessionSelect = `SELECT c.id, c.opened_at, c.opening_cash, c.opened_by, COALESCE(u.username, ''),
	c.closed_at, c.closing_cash, c.expected_cash, c.difference, c.notes, COALESCE(c.closed_by, 0), COALESCE(v.username, ''),
	c.tracks_session_id
	FROM cash_sessions c LEFT JOIN users u ON u.id = c.opened_by LEFT JOIN users v ON v.id = c.closed_by`

func scanCashSession(r interface{ Scan(...any) error }) (domain.CashSession, error) {
	var s domain.CashSession
	var opened, closed sql.NullString
	var opening int64
	var closing, expected, difference sql.NullInt64
	var closedBy sql.NullInt64
	var tracksSession int
	err := r.Scan(&s.ID, &opened, &opening, &s.OpenedBy, &s.OpenedByName, &closed, &closing, &expected,
		&difference, &s.Notes, &closedBy, &s.ClosedByName, &tracksSession)
	s.OpenedAt = parseNullTS(opened)
	s.ClosedAt = parseNullTS(closed)
	s.OpeningCash = money.Money(opening)
	s.ClosingCash, s.ExpectedCash, s.Difference = money.Money(closing.Int64), money.Money(expected.Int64), money.Money(difference.Int64)
	s.ClosedBy = closedBy.Int64
	s.TracksSessionID = tracksSession == 1
	return s, err
}

func InsertCashSession(ctx context.Context, q DBTX, s *domain.CashSession, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO cash_sessions (opened_at, opening_cash, opened_by, notes, tracks_session_id) VALUES (?,?,?,?,1)`,
		ts(now), int64(s.OpeningCash), s.OpenedBy, s.Notes)
	if err != nil {
		return mapErr(err, "open cash drawer")
	}
	s.ID, _ = res.LastInsertId()
	s.OpenedAt = now
	s.TracksSessionID = true
	return nil
}

// OpenCashSessionID returns the id of the currently open drawer session, or 0
// when no session is open.
func OpenCashSessionID(ctx context.Context, q DBTX) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM cash_sessions WHERE closed_at IS NULL ORDER BY id DESC LIMIT 1`).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, mapErr(err, "open cash drawer")
	}
	return id, nil
}

func GetOpenCashSession(ctx context.Context, q DBTX) (domain.CashSession, error) {
	s, err := scanCashSession(q.QueryRowContext(ctx, cashSessionSelect+` WHERE c.closed_at IS NULL ORDER BY c.id DESC LIMIT 1`))
	return s, mapErr(err, "open cash drawer")
}

func GetCashSession(ctx context.Context, q DBTX, id int64) (domain.CashSession, error) {
	s, err := scanCashSession(q.QueryRowContext(ctx, cashSessionSelect+` WHERE c.id = ?`, id))
	return s, mapErr(err, "cash drawer session")
}

func ListCashSessions(ctx context.Context, q DBTX, limit int) ([]domain.CashSession, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := q.QueryContext(ctx, cashSessionSelect+` ORDER BY c.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, mapErr(err, "list cash drawer sessions")
	}
	defer rows.Close()
	var out []domain.CashSession
	for rows.Next() {
		s, err := scanCashSession(rows)
		if err != nil {
			return nil, mapErr(err, "list cash drawer sessions")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func CloseCashSession(ctx context.Context, q DBTX, id int64, closing, expected, difference money.Money, notes string, closedBy int64, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE cash_sessions SET closed_at=?, closing_cash=?, expected_cash=?, difference=?,
		notes=?, closed_by=? WHERE id=? AND closed_at IS NULL`,
		ts(now), int64(closing), int64(expected), int64(difference), notes, closedBy, id)
	return affected(res, err, "close cash drawer")
}

func InsertCashAdjustment(ctx context.Context, q DBTX, a *domain.CashAdjustment, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO cash_adjustments (session_id, amount, reason, created_by, created_at)
		VALUES (?,?,?,?,?)`, nullID(a.SessionID), int64(a.Amount), a.Reason, a.CreatedBy, ts(now))
	if err != nil {
		return mapErr(err, "save cash adjustment")
	}
	a.ID, _ = res.LastInsertId()
	a.CreatedAt = now
	return nil
}

func ListCashAdjustments(ctx context.Context, q DBTX, sessionID int64) ([]domain.CashAdjustment, error) {
	query := `SELECT id, COALESCE(session_id, 0), amount, reason, created_by, created_at FROM cash_adjustments`
	var args []any
	if sessionID > 0 {
		query += ` WHERE session_id = ?`
		args = append(args, sessionID)
	}
	query += ` ORDER BY id DESC LIMIT 500`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list cash adjustments")
	}
	defer rows.Close()
	var out []domain.CashAdjustment
	for rows.Next() {
		var a domain.CashAdjustment
		var amount int64
		var created string
		if err := rows.Scan(&a.ID, &a.SessionID, &amount, &a.Reason, &a.CreatedBy, &created); err != nil {
			return nil, mapErr(err, "list cash adjustments")
		}
		a.Amount, a.CreatedAt = money.Money(amount), parseTS(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

// CashSummaryForSessionID calculates the exact expected drawer movement for a
// session. Sessions created after schema v3 reconcile strictly by
// cash_session_id so same-day expenses and boundary-second transactions are
// never double-counted. Legacy pre-v3 sessions fall back to [from, to) timestamps.
func CashSummaryForSessionID(ctx context.Context, q DBTX, s domain.CashSession, end time.Time, fromDate, toDate string) (domain.CashSummary, error) {
	if s.TracksSessionID {
		return cashSummaryBySession(ctx, q, s.ID)
	}
	return CashSummary(ctx, q, s.OpenedAt, end, fromDate, toDate)
}

func cashSummaryBySession(ctx context.Context, q DBTX, sessionID int64) (domain.CashSummary, error) {
	var s domain.CashSummary
	var sales, refunds, customer, supplier, supplierRefunds, expenses, adjustments int64
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM payments
		WHERE method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&sales); err != nil {
		return s, mapErr(err, "cash sales")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(cash_refund), 0) FROM returns
		WHERE refund_method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&refunds); err != nil {
		return s, mapErr(err, "cash refunds")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM customer_payments
		WHERE method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&customer); err != nil {
		return s, mapErr(err, "customer cash payments")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM supplier_payments
		WHERE amount > 0 AND method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&supplier); err != nil {
		return s, mapErr(err, "supplier cash payments")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(-amount), 0) FROM supplier_payments
		WHERE amount < 0 AND method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&supplierRefunds); err != nil {
		return s, mapErr(err, "supplier cash refunds")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE payment_method = 'cash' AND cash_session_id = ?`, sessionID).Scan(&expenses); err != nil {
		return s, mapErr(err, "cash expenses")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM cash_adjustments
		WHERE session_id = ?`, sessionID).Scan(&adjustments); err != nil {
		return s, mapErr(err, "cash adjustments")
	}
	s.CashSales, s.CashRefunds, s.CustomerCashPayments = money.Money(sales), money.Money(refunds), money.Money(customer)
	s.SupplierCashPayments, s.SupplierCashRefunds = money.Money(supplier), money.Money(supplierRefunds)
	s.CashExpenses, s.Adjustments = money.Money(expenses), money.Money(adjustments)
	s.ExpectedCash = s.CashSales - s.CashRefunds + s.CustomerCashPayments -
		s.SupplierCashPayments + s.SupplierCashRefunds - s.CashExpenses + s.Adjustments
	return s, nil
}

// CashSummary calculates the expected drawer amount for a period using
// half-open [from, to) bounds so back-to-back shifts do not overlap.
// Kept for legacy pre-v3 sessions.
func CashSummary(ctx context.Context, q DBTX, from, to time.Time, fromDate, toDate string) (domain.CashSummary, error) {
	var s domain.CashSummary
	var sales, refunds, customer, supplier, supplierRefunds, expenses, adjustments int64
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(p.amount), 0) FROM payments p
		JOIN sales s ON s.id = p.sale_id WHERE p.method = 'cash' AND s.created_at >= ? AND s.created_at < ?`,
		ts(from), ts(to)).Scan(&sales); err != nil {
		return s, mapErr(err, "cash sales")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(cash_refund), 0) FROM returns
		WHERE refund_method = 'cash' AND created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&refunds); err != nil {
		return s, mapErr(err, "cash refunds")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM customer_payments
		WHERE method = 'cash' AND created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&customer); err != nil {
		return s, mapErr(err, "customer cash payments")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM supplier_payments
		WHERE amount > 0 AND method = 'cash' AND created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&supplier); err != nil {
		return s, mapErr(err, "supplier cash payments")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(-amount), 0) FROM supplier_payments
		WHERE amount < 0 AND method = 'cash' AND created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&supplierRefunds); err != nil {
		return s, mapErr(err, "supplier cash refunds")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE payment_method = 'cash' AND expense_date >= ? AND expense_date <= ?`, fromDate, toDate).Scan(&expenses); err != nil {
		return s, mapErr(err, "cash expenses")
	}
	if err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM cash_adjustments
		WHERE created_at >= ? AND created_at < ?`, ts(from), ts(to)).Scan(&adjustments); err != nil {
		return s, mapErr(err, "cash adjustments")
	}
	s.CashSales, s.CashRefunds, s.CustomerCashPayments = money.Money(sales), money.Money(refunds), money.Money(customer)
	s.SupplierCashPayments, s.SupplierCashRefunds = money.Money(supplier), money.Money(supplierRefunds)
	s.CashExpenses, s.Adjustments = money.Money(expenses), money.Money(adjustments)
	s.ExpectedCash = s.CashSales - s.CashRefunds + s.CustomerCashPayments -
		s.SupplierCashPayments + s.SupplierCashRefunds - s.CashExpenses + s.Adjustments
	return s, nil
}
