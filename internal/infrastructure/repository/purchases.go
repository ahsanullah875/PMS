package repository

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const purchaseSelect = `SELECT p.id, p.purchase_number, p.supplier_id, s.name, p.invoice_number, p.purchase_date, p.status,
	p.subtotal, p.discount, p.additional_costs, p.total, p.returned_amount, p.payment_status, p.amount_paid, p.notes,
	p.created_by, COALESCE(p.received_by, 0), p.received_at, p.created_at, p.updated_at
	FROM purchases p JOIN suppliers s ON s.id = p.supplier_id`

func scanPurchase(r interface{ Scan(...any) error }) (domain.Purchase, error) {
	var p domain.Purchase
	var date, status, pay, created, updated string
	var sub, disc, add, total, returned, paid int64
	var received sql.NullString
	err := r.Scan(&p.ID, &p.PurchaseNumber, &p.SupplierID, &p.SupplierName, &p.InvoiceNumber, &date, &status,
		&sub, &disc, &add, &total, &returned, &pay, &paid, &p.Notes, &p.CreatedBy, &p.ReceivedBy, &received, &created, &updated)
	p.PurchaseDate = parseDate(date)
	p.Status, p.PaymentStatus = domain.PurchaseStatus(status), domain.PaymentStatus(pay)
	p.Subtotal, p.Discount, p.AdditionalCosts, p.Total, p.ReturnedAmount, p.AmountPaid =
		money.Money(sub), money.Money(disc), money.Money(add), money.Money(total), money.Money(returned), money.Money(paid)
	p.ReceivedAt = parseNullTS(received)
	p.CreatedAt, p.UpdatedAt = parseTS(created), parseTS(updated)
	return p, err
}

func insertPurchaseItems(ctx context.Context, q DBTX, p *domain.Purchase) error {
	for i := range p.Items {
		it := &p.Items[i]
		res, err := q.ExecContext(ctx, `INSERT INTO purchase_items (purchase_id, medicine_id, batch_no, expiry_date, quantity,
			unit_cost, unit_price, line_total) VALUES (?,?,?,?,?,?,?,?)`,
			p.ID, it.MedicineID, it.BatchNo, dateStr(it.ExpiryDate), it.Quantity, int64(it.UnitCost), int64(it.UnitPrice), int64(it.LineTotal))
		if err != nil {
			return mapErr(err, "save purchase item")
		}
		it.ID, _ = res.LastInsertId()
		it.PurchaseID = p.ID
	}
	return nil
}

// InsertPurchase saves a new draft purchase and its items.
func InsertPurchase(ctx context.Context, q DBTX, p *domain.Purchase, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO purchases (purchase_number, supplier_id, invoice_number, purchase_date, status,
		subtotal, discount, additional_costs, total, payment_status, amount_paid, notes, created_by, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		p.PurchaseNumber, p.SupplierID, p.InvoiceNumber, dateStr(p.PurchaseDate), string(p.Status),
		int64(p.Subtotal), int64(p.Discount), int64(p.AdditionalCosts), int64(p.Total), string(p.PaymentStatus), int64(p.AmountPaid),
		p.Notes, p.CreatedBy, ts(now), ts(now))
	if err != nil {
		return mapErr(err, "save purchase (this supplier invoice number may already be recorded)")
	}
	p.ID, _ = res.LastInsertId()
	p.CreatedAt, p.UpdatedAt = now, now
	return insertPurchaseItems(ctx, q, p)
}

// UpdateDraftPurchase rewrites a draft's header and items. It only touches
// purchases whose status is still 'draft'.
func UpdateDraftPurchase(ctx context.Context, q DBTX, p *domain.Purchase, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE purchases SET supplier_id=?, invoice_number=?, purchase_date=?, subtotal=?, discount=?,
		additional_costs=?, total=?, notes=?, updated_at=? WHERE id=? AND status='draft'`,
		p.SupplierID, p.InvoiceNumber, dateStr(p.PurchaseDate), int64(p.Subtotal), int64(p.Discount),
		int64(p.AdditionalCosts), int64(p.Total), p.Notes, ts(now), p.ID)
	if err != nil {
		return mapErr(err, "update purchase (this supplier invoice number may already be recorded)")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: only draft purchases can be edited", domain.ErrConflict)
	}
	if _, err := q.ExecContext(ctx, `DELETE FROM purchase_items WHERE purchase_id = ?`, p.ID); err != nil {
		return mapErr(err, "update purchase items")
	}
	return insertPurchaseItems(ctx, q, p)
}

func GetPurchase(ctx context.Context, q DBTX, id int64) (domain.Purchase, error) {
	p, err := scanPurchase(q.QueryRowContext(ctx, purchaseSelect+` WHERE p.id = ?`, id))
	if err != nil {
		return p, mapErr(err, "purchase")
	}
	rows, err := q.QueryContext(ctx, `SELECT i.id, i.purchase_id, i.medicine_id, m.name, i.batch_no, i.expiry_date, i.quantity,
		i.unit_cost, i.unit_price, i.line_total, COALESCE(i.batch_id, 0), i.returned_quantity
		FROM purchase_items i JOIN medicines m ON m.id = i.medicine_id WHERE i.purchase_id = ? ORDER BY i.id`, id)
	if err != nil {
		return p, mapErr(err, "purchase items")
	}
	defer rows.Close()
	for rows.Next() {
		var it domain.PurchaseItem
		var expiry string
		var cost, price, line int64
		if err := rows.Scan(&it.ID, &it.PurchaseID, &it.MedicineID, &it.MedicineName, &it.BatchNo, &expiry, &it.Quantity,
			&cost, &price, &line, &it.BatchID, &it.ReturnedQuantity); err != nil {
			return p, mapErr(err, "purchase items")
		}
		it.ExpiryDate = parseDate(expiry)
		it.UnitCost, it.UnitPrice, it.LineTotal = money.Money(cost), money.Money(price), money.Money(line)
		p.Items = append(p.Items, it)
	}
	return p, rows.Err()
}

type PurchaseFilter struct {
	SupplierID int64
	Status     domain.PurchaseStatus
	From, To   time.Time // purchase dates, inclusive; zero = unbounded
	Limit      int
	NoLimit    bool
}

func ListPurchases(ctx context.Context, q DBTX, f PurchaseFilter) ([]domain.Purchase, error) {
	query := purchaseSelect + ` WHERE 1=1`
	var args []any
	if f.SupplierID > 0 {
		query += ` AND p.supplier_id = ?`
		args = append(args, f.SupplierID)
	}
	if f.Status != "" {
		query += ` AND p.status = ?`
		args = append(args, string(f.Status))
	}
	if !f.From.IsZero() {
		query += ` AND p.purchase_date >= ?`
		args = append(args, dateStr(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND p.purchase_date <= ?`
		args = append(args, dateStr(f.To))
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 1000
		}
		query += ` ORDER BY p.purchase_date DESC, p.id DESC LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY p.purchase_date DESC, p.id DESC`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list purchases")
	}
	defer rows.Close()
	var out []domain.Purchase
	for rows.Next() {
		p, err := scanPurchase(rows)
		if err != nil {
			return nil, mapErr(err, "list purchases")
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// MarkPurchaseReceived flips draft -> received. The `status = 'draft'`
// condition is what stops a purchase from being received twice: the second
// attempt changes zero rows and is refused.
func MarkPurchaseReceived(ctx context.Context, q DBTX, id, userID int64, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE purchases SET status='received', received_by=?, received_at=?, updated_at=?
		WHERE id=? AND status='draft'`, userID, ts(now), ts(now), id)
	if err != nil {
		return mapErr(err, "receive purchase")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: this purchase has already been received, cancelled, or does not exist", domain.ErrConflict)
	}
	return nil
}

// ChangePurchaseStatus moves a purchase from one status to another.
func ChangePurchaseStatus(ctx context.Context, q DBTX, id int64, from, to domain.PurchaseStatus, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE purchases SET status=?, updated_at=? WHERE id=? AND status=?`, string(to), ts(now), id, string(from))
	if err != nil {
		return mapErr(err, "change purchase status")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: purchase is not in the '%s' state", domain.ErrConflict, from)
	}
	return nil
}

func SetPurchaseItemBatch(ctx context.Context, q DBTX, itemID, batchID int64) error {
	_, err := q.ExecContext(ctx, `UPDATE purchase_items SET batch_id = ? WHERE id = ?`, batchID, itemID)
	return mapErr(err, "link purchase item to batch")
}

func UpdatePurchasePayment(ctx context.Context, q DBTX, id int64, paid money.Money, status domain.PaymentStatus, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE purchases SET amount_paid=?, payment_status=?, updated_at=? WHERE id=?`,
		int64(paid), string(status), ts(now), id)
	return affected(res, err, "update purchase payment")
}

// AddPurchaseItemReturned increases the returned quantity of a purchase line,
// refusing to return more than was received.
func AddPurchaseItemReturned(ctx context.Context, q DBTX, itemID, qty int64) error {
	res, err := q.ExecContext(ctx, `UPDATE purchase_items SET returned_quantity = returned_quantity + ?
		WHERE id = ? AND returned_quantity + ? <= quantity`, qty, itemID, qty)
	if err != nil {
		return mapErr(err, "record returned purchase quantity")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return fmt.Errorf("%w: cannot return more units than were received on this purchase line", domain.ErrConflict)
	}
	return nil
}
