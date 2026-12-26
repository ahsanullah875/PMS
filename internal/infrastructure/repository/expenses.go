package repository

import (
	"context"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const expenseSelect = `SELECT e.id, e.category, e.description, e.amount, e.expense_date, e.payment_method,
	e.reference, COALESCE(e.cash_session_id, 0), e.created_by, COALESCE(u.username, ''), e.created_at, e.updated_at
	FROM expenses e LEFT JOIN users u ON u.id = e.created_by`

func scanExpense(r interface{ Scan(...any) error }) (domain.Expense, error) {
	var e domain.Expense
	var date, method, created, updated string
	var amount int64
	err := r.Scan(&e.ID, &e.Category, &e.Description, &amount, &date, &method, &e.Reference,
		&e.CashSessionID, &e.CreatedBy, &e.CreatedByName, &created, &updated)
	e.Amount, e.PaymentMethod = money.Money(amount), domain.PaymentMethod(method)
	e.ExpenseDate = parseDate(date)
	e.CreatedAt, e.UpdatedAt = parseTS(created), parseTS(updated)
	return e, err
}

func InsertExpense(ctx context.Context, q DBTX, e *domain.Expense, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO expenses (category, description, amount, expense_date, payment_method,
		reference, cash_session_id, created_by, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		e.Category, e.Description, int64(e.Amount), dateStr(e.ExpenseDate), string(e.PaymentMethod),
		e.Reference, nullID(e.CashSessionID), e.CreatedBy, ts(now), ts(now))
	if err != nil {
		return mapErr(err, "save expense")
	}
	e.ID, _ = res.LastInsertId()
	e.CreatedAt, e.UpdatedAt = now, now
	return nil
}

func UpdateExpense(ctx context.Context, q DBTX, e domain.Expense, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE expenses SET category=?, description=?, amount=?, expense_date=?,
		payment_method=?, reference=?, cash_session_id=?, updated_at=? WHERE id=?`, e.Category, e.Description, int64(e.Amount),
		dateStr(e.ExpenseDate), string(e.PaymentMethod), e.Reference, nullID(e.CashSessionID), ts(now), e.ID)
	return affected(res, err, "update expense")
}

func DeleteExpense(ctx context.Context, q DBTX, id int64) error {
	res, err := q.ExecContext(ctx, `DELETE FROM expenses WHERE id = ?`, id)
	return affected(res, err, "delete expense")
}

func GetExpense(ctx context.Context, q DBTX, id int64) (domain.Expense, error) {
	e, err := scanExpense(q.QueryRowContext(ctx, expenseSelect+` WHERE e.id = ?`, id))
	return e, mapErr(err, "expense")
}

type ExpenseFilter struct {
	From, To time.Time // expense dates; zero = unbounded
	Category string
	Limit    int
	NoLimit  bool
}

func ListExpenses(ctx context.Context, q DBTX, f ExpenseFilter) ([]domain.Expense, error) {
	query := expenseSelect + ` WHERE 1=1`
	var args []any
	if !f.From.IsZero() {
		query += ` AND e.expense_date >= ?`
		args = append(args, dateStr(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND e.expense_date <= ?`
		args = append(args, dateStr(f.To))
	}
	if c := strings.TrimSpace(f.Category); c != "" {
		query += ` AND e.category = ?`
		args = append(args, c)
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 1000
		}
		query += ` ORDER BY e.expense_date DESC, e.id DESC LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY e.expense_date DESC, e.id DESC`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list expenses")
	}
	defer rows.Close()
	var out []domain.Expense
	for rows.Next() {
		e, err := scanExpense(rows)
		if err != nil {
			return nil, mapErr(err, "list expenses")
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// SumExpenses totals expenses in the given date range.
func SumExpenses(ctx context.Context, q DBTX, from, to time.Time) (money.Money, error) {
	var n int64
	err := q.QueryRowContext(ctx, `SELECT COALESCE(SUM(amount), 0) FROM expenses
		WHERE expense_date >= ? AND expense_date <= ?`, dateStr(from), dateStr(to)).Scan(&n)
	return money.Money(n), mapErr(err, "expense total")
}
