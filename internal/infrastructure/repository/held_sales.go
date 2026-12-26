package repository

import (
	"context"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const heldSelect = `SELECT h.id, h.hold_number, h.cashier_id, u.username, COALESCE(h.customer_id, 0), COALESCE(c.name, ''),
	h.cart_json, h.discount, h.notes, h.created_at
	FROM held_sales h JOIN users u ON u.id = h.cashier_id LEFT JOIN customers c ON c.id = h.customer_id`

func scanHeld(r interface{ Scan(...any) error }) (domain.HeldSale, error) {
	var h domain.HeldSale
	var created string
	var discount int64
	err := r.Scan(&h.ID, &h.HoldNumber, &h.CashierID, &h.CashierName, &h.CustomerID, &h.CustomerName,
		&h.CartJSON, &discount, &h.Notes, &created)
	h.Discount = money.Money(discount)
	h.CreatedAt = parseTS(created)
	return h, err
}

func InsertHeldSale(ctx context.Context, q DBTX, h *domain.HeldSale, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO held_sales (hold_number, cashier_id, customer_id, cart_json, discount, notes, created_at)
		VALUES (?,?,?,?,?,?,?)`, h.HoldNumber, h.CashierID, nullID(h.CustomerID), h.CartJSON, int64(h.Discount), h.Notes, ts(now))
	if err != nil {
		return mapErr(err, "park sale")
	}
	h.ID, _ = res.LastInsertId()
	h.CreatedAt = now
	return nil
}

func GetHeldSale(ctx context.Context, q DBTX, id int64) (domain.HeldSale, error) {
	h, err := scanHeld(q.QueryRowContext(ctx, heldSelect+` WHERE h.id = ?`, id))
	return h, mapErr(err, "parked sale")
}

func ListHeldSales(ctx context.Context, q DBTX, cashierID int64, limit int) ([]domain.HeldSale, error) {
	query := heldSelect + ` WHERE 1=1`
	var args []any
	if cashierID > 0 {
		query += ` AND h.cashier_id = ?`
		args = append(args, cashierID)
	}
	if limit <= 0 {
		limit = 200
	}
	query += ` ORDER BY h.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list parked sales")
	}
	defer rows.Close()
	var out []domain.HeldSale
	for rows.Next() {
		h, err := scanHeld(rows)
		if err != nil {
			return nil, mapErr(err, "list parked sales")
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func DeleteHeldSale(ctx context.Context, q DBTX, id int64) error {
	res, err := q.ExecContext(ctx, `DELETE FROM held_sales WHERE id = ?`, id)
	return affected(res, err, "delete parked sale")
}

func CountHeldSales(ctx context.Context, q DBTX) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM held_sales`).Scan(&n)
	return n, mapErr(err, "count parked sales")
}
