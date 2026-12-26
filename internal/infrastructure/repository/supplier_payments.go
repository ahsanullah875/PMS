package repository

import (
	"context"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const supplierPaymentSelect = `SELECT p.id, p.supplier_id, s.name, COALESCE(p.purchase_id, 0), COALESCE(pu.purchase_number, ''),
	p.amount, p.kind, p.method, p.reference, p.notes, p.created_by, p.created_at
	FROM supplier_payments p JOIN suppliers s ON s.id = p.supplier_id
	LEFT JOIN purchases pu ON pu.id = p.purchase_id`

func scanSupplierPayment(r interface{ Scan(...any) error }) (domain.SupplierPayment, error) {
	var p domain.SupplierPayment
	var kind, method, created string
	var amount int64
	err := r.Scan(&p.ID, &p.SupplierID, &p.SupplierName, &p.PurchaseID, &p.PurchaseNumber, &amount,
		&kind, &method, &p.Reference, &p.Notes, &p.CreatedBy, &created)
	p.Amount, p.Kind, p.Method = money.Money(amount), kind, domain.PaymentMethod(method)
	p.CreatedAt = parseTS(created)
	return p, err
}

func InsertSupplierPayment(ctx context.Context, q DBTX, p *domain.SupplierPayment, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO supplier_payments (supplier_id, purchase_id, amount, kind, method, reference, notes, cash_session_id, created_by, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?)`, p.SupplierID, nullID(p.PurchaseID), int64(p.Amount), p.Kind, string(p.Method),
		p.Reference, p.Notes, nullID(p.CashSessionID), p.CreatedBy, ts(now))
	if err != nil {
		return mapErr(err, "save supplier payment")
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt = now
	return nil
}

type SupplierPaymentFilter struct {
	SupplierID int64
	PurchaseID int64
	From, To   time.Time
	Limit      int
}

func ListSupplierPayments(ctx context.Context, q DBTX, f SupplierPaymentFilter) ([]domain.SupplierPayment, error) {
	query := supplierPaymentSelect + ` WHERE 1=1`
	var args []any
	if f.SupplierID > 0 {
		query += ` AND p.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	if f.PurchaseID > 0 {
		query += ` AND p.purchase_id = ?`
		args = append(args, f.PurchaseID)
	}
	if !f.From.IsZero() {
		query += ` AND p.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND p.created_at < ?`
		args = append(args, ts(f.To))
	}
	if f.Limit <= 0 {
		f.Limit = 1000
	}
	query += ` ORDER BY p.id DESC LIMIT ?`
	args = append(args, f.Limit)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list supplier payments")
	}
	defer rows.Close()
	var out []domain.SupplierPayment
	for rows.Next() {
		p, err := scanSupplierPayment(rows)
		if err != nil {
			return nil, mapErr(err, "list supplier payments")
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// UpdatePurchaseAfterReturn records a supplier return against the invoice and
// recalculates the payment status.
func UpdatePurchaseAfterReturn(ctx context.Context, q DBTX, id int64, returned, paid money.Money, status domain.PaymentStatus, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE purchases SET returned_amount = ?, amount_paid = ?, payment_status = ?, updated_at = ? WHERE id = ?`,
		int64(returned), int64(paid), string(status), ts(now), id)
	return affected(res, err, "update purchase after return")
}
