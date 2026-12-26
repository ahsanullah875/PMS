package repository

import (
	"context"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const purchaseReturnSelect = `SELECT r.id, r.return_number, r.purchase_id, p.purchase_number, r.supplier_id, s.name,
	r.reason, r.refund_amount, r.refund_method, r.reference, r.created_by, COALESCE(u.username, ''), r.created_at
	FROM purchase_returns r JOIN purchases p ON p.id = r.purchase_id
	JOIN suppliers s ON s.id = r.supplier_id LEFT JOIN users u ON u.id = r.created_by`

func scanPurchaseReturn(r interface{ Scan(...any) error }) (domain.PurchaseReturn, error) {
	var x domain.PurchaseReturn
	var amount int64
	var created string
	err := r.Scan(&x.ID, &x.ReturnNumber, &x.PurchaseID, &x.PurchaseNumber, &x.SupplierID, &x.SupplierName,
		&x.Reason, &amount, &x.RefundMethod, &x.Reference, &x.CreatedBy, &x.CreatedByName, &created)
	x.RefundAmount = money.Money(amount)
	x.CreatedAt = parseTS(created)
	return x, err
}

func InsertPurchaseReturn(ctx context.Context, q DBTX, r *domain.PurchaseReturn, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO purchase_returns (return_number, purchase_id, supplier_id, reason,
		refund_amount, refund_method, reference, created_by, created_at) VALUES (?,?,?,?,?,?,?,?,?)`,
		r.ReturnNumber, r.PurchaseID, r.SupplierID, r.Reason, int64(r.RefundAmount), r.RefundMethod,
		r.Reference, r.CreatedBy, ts(now))
	if err != nil {
		return mapErr(err, "save purchase return")
	}
	r.ID, _ = res.LastInsertId()
	r.CreatedAt = now
	for i := range r.Items {
		it := &r.Items[i]
		rr, err := q.ExecContext(ctx, `INSERT INTO purchase_return_items (purchase_return_id, purchase_item_id, batch_id,
			quantity, unit_cost, line_total) VALUES (?,?,?,?,?,?)`,
			r.ID, it.PurchaseItemID, it.BatchID, it.Quantity, int64(it.UnitCost), int64(it.LineTotal))
		if err != nil {
			return mapErr(err, "save purchase return item")
		}
		it.ID, it.PurchaseReturnID = lastID(rr), r.ID
	}
	return nil
}

func GetPurchaseReturn(ctx context.Context, q DBTX, id int64) (domain.PurchaseReturn, error) {
	r, err := scanPurchaseReturn(q.QueryRowContext(ctx, purchaseReturnSelect+` WHERE r.id = ?`, id))
	if err != nil {
		return r, mapErr(err, "purchase return")
	}
	rows, err := q.QueryContext(ctx, `SELECT i.id, i.purchase_return_id, i.purchase_item_id, pi.medicine_id, m.name,
		i.batch_id, b.batch_no, i.quantity, i.unit_cost, i.line_total
		FROM purchase_return_items i JOIN purchase_items pi ON pi.id = i.purchase_item_id
		JOIN medicines m ON m.id = pi.medicine_id JOIN batches b ON b.id = i.batch_id
		WHERE i.purchase_return_id = ? ORDER BY i.id`, id)
	if err != nil {
		return r, mapErr(err, "purchase return items")
	}
	defer rows.Close()
	for rows.Next() {
		var it domain.PurchaseReturnItem
		var cost, line int64
		if err := rows.Scan(&it.ID, &it.PurchaseReturnID, &it.PurchaseItemID, &it.MedicineID, &it.MedicineName,
			&it.BatchID, &it.BatchNo, &it.Quantity, &cost, &line); err != nil {
			return r, mapErr(err, "purchase return items")
		}
		it.UnitCost, it.LineTotal = money.Money(cost), money.Money(line)
		r.Items = append(r.Items, it)
	}
	return r, rows.Err()
}

type PurchaseReturnFilter struct {
	PurchaseID int64
	SupplierID int64
	From, To   time.Time
	Limit      int
	NoLimit    bool
}

func ListPurchaseReturns(ctx context.Context, q DBTX, f PurchaseReturnFilter) ([]domain.PurchaseReturn, error) {
	query := purchaseReturnSelect + ` WHERE 1=1`
	var args []any
	if f.PurchaseID > 0 {
		query += ` AND r.purchase_id = ?`
		args = append(args, f.PurchaseID)
	}
	if f.SupplierID > 0 {
		query += ` AND r.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	if !f.From.IsZero() {
		query += ` AND r.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND r.created_at < ?`
		args = append(args, ts(f.To))
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 1000
		}
		query += ` ORDER BY r.id DESC LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY r.id DESC`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list purchase returns")
	}
	defer rows.Close()
	var out []domain.PurchaseReturn
	for rows.Next() {
		r, err := scanPurchaseReturn(rows)
		if err != nil {
			return nil, mapErr(err, "list purchase returns")
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
