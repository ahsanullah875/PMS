package repository

import (
	"context"
	"fmt"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/money"
)

const batchSelect = `SELECT b.id, b.medicine_id, b.batch_no, b.expiry_date, b.unit_cost, b.unit_price, b.quantity, b.status,
	COALESCE(b.supplier_id, 0), COALESCE(b.purchase_id, 0), COALESCE(b.source_return_id, 0), b.notes, b.created_at, b.updated_at, m.name
	FROM batches b JOIN medicines m ON m.id = b.medicine_id`

func scanBatch(r interface{ Scan(...any) error }) (domain.Batch, error) {
	var b domain.Batch
	var expiry, status, created, updated string
	var cost, price int64
	err := r.Scan(&b.ID, &b.MedicineID, &b.BatchNo, &expiry, &cost, &price, &b.Quantity, &status,
		&b.SupplierID, &b.PurchaseID, &b.SourceReturnID, &b.Notes, &created, &updated, &b.MedicineName)
	b.ExpiryDate = parseDate(expiry)
	b.UnitCost, b.UnitPrice = money.Money(cost), money.Money(price)
	b.Status = domain.BatchStatus(status)
	b.CreatedAt, b.UpdatedAt = parseTS(created), parseTS(updated)
	return b, err
}

func InsertBatch(ctx context.Context, q DBTX, b *domain.Batch, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO batches (medicine_id, batch_no, expiry_date, unit_cost, unit_price, quantity, status,
		supplier_id, purchase_id, source_return_id, notes, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		b.MedicineID, b.BatchNo, dateStr(b.ExpiryDate), int64(b.UnitCost), int64(b.UnitPrice), b.Quantity, string(b.Status),
		nullID(b.SupplierID), nullID(b.PurchaseID), nullID(b.SourceReturnID), b.Notes, ts(now), ts(now))
	if err != nil {
		return mapErr(err, "save batch")
	}
	b.ID, _ = res.LastInsertId()
	b.CreatedAt, b.UpdatedAt = now, now
	return nil
}

func GetBatch(ctx context.Context, q DBTX, id int64) (domain.Batch, error) {
	b, err := scanBatch(q.QueryRowContext(ctx, batchSelect+` WHERE b.id = ?`, id))
	return b, mapErr(err, "batch")
}

type BatchFilter struct {
	MedicineID     int64
	Search         string
	Status         domain.BatchStatus // "" = any
	ExpiredOnly    bool               // expiry before Today
	NearExpiryDays int                // >0: only batches (not yet expired) expiring within N days
	IncludeEmpty   bool
	Today          time.Time
	Limit          int
	NoLimit        bool
}

func ListBatches(ctx context.Context, q DBTX, f BatchFilter) ([]domain.Batch, error) {
	query := batchSelect + ` WHERE 1=1`
	var args []any
	if f.MedicineID > 0 {
		query += ` AND b.medicine_id = ?`
		args = append(args, f.MedicineID)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		p := likePattern(s)
		query += ` AND (m.name LIKE ? ESCAPE '\' OR m.generic_name LIKE ? ESCAPE '\' OR b.batch_no LIKE ? ESCAPE '\' OR m.barcode LIKE ? ESCAPE '\')`
		args = append(args, p, p, p, p)
	}
	if f.Status != "" {
		query += ` AND b.status = ?`
		args = append(args, string(f.Status))
	}
	if !f.IncludeEmpty {
		query += ` AND b.quantity > 0`
	}
	if f.ExpiredOnly {
		query += ` AND b.expiry_date < ?`
		args = append(args, dateStr(f.Today))
	}
	if f.NearExpiryDays > 0 {
		query += ` AND b.expiry_date >= ? AND b.expiry_date <= ?`
		args = append(args, dateStr(f.Today), dateStr(f.Today.AddDate(0, 0, f.NearExpiryDays)))
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 2000
		}
		query += ` ORDER BY b.expiry_date, b.id LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY b.expiry_date, b.id`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list batches")
	}
	defer rows.Close()
	var out []domain.Batch
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, mapErr(err, "list batches")
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ExpiryCounts returns exact counts of near-expiry (available, non-empty) and
// expired (non-empty) batches without any row-limit truncation.
func ExpiryCounts(ctx context.Context, q DBTX, today time.Time, nearExpiryDays int) (expired, near int, err error) {
	t := dateStr(today)
	limitDate := dateStr(today.AddDate(0, 0, nearExpiryDays))
	err = q.QueryRowContext(ctx, `SELECT
		COALESCE(SUM(CASE WHEN expiry_date < ? THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status = 'available' AND expiry_date >= ? AND expiry_date <= ? THEN 1 ELSE 0 END), 0)
		FROM batches WHERE quantity > 0`, t, t, limitDate).Scan(&expired, &near)
	return expired, near, mapErr(err, "expiry counts")
}

// FirstSellablePrices returns the FEFO unit selling price for each requested
// medicine in a single query, avoiding N+1 lookups during POS search.
func FirstSellablePrices(ctx context.Context, q DBTX, medicineIDs []int64, today time.Time) (map[int64]money.Money, error) {
	out := make(map[int64]money.Money, len(medicineIDs))
	if len(medicineIDs) == 0 {
		return out, nil
	}
	placeholders := make([]string, len(medicineIDs))
	args := make([]any, 0, len(medicineIDs)+1)
	args = append(args, dateStr(today))
	for i, id := range medicineIDs {
		placeholders[i] = "?"
		args = append(args, id)
	}
	query := `SELECT medicine_id, unit_price FROM batches
		WHERE status = 'available' AND quantity > 0 AND expiry_date >= ?
		AND medicine_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY medicine_id, expiry_date, id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "sellable prices")
	}
	defer rows.Close()
	for rows.Next() {
		var medID, price int64
		if err := rows.Scan(&medID, &price); err != nil {
			return nil, mapErr(err, "sellable prices")
		}
		if _, seen := out[medID]; !seen {
			out[medID] = money.Money(price)
		}
	}
	return out, rows.Err()
}

// ChangeBatchQuantity adds delta (positive or negative) to a batch and returns
// the new quantity. The UPDATE itself refuses to go below zero, so even if two
// operations raced, stock could never become negative.
func ChangeBatchQuantity(ctx context.Context, q DBTX, batchID, delta int64, now time.Time) (int64, error) {
	res, err := q.ExecContext(ctx, `UPDATE batches SET quantity = quantity + ?, updated_at = ?
		WHERE id = ? AND quantity + ? >= 0`, delta, ts(now), batchID, delta)
	if err != nil {
		return 0, mapErr(err, "change stock")
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var exists int
		if err := q.QueryRowContext(ctx, `SELECT 1 FROM batches WHERE id = ?`, batchID).Scan(&exists); err != nil {
			return 0, mapErr(err, "batch")
		}
		return 0, fmt.Errorf("%w: batch %d does not have enough units", domain.ErrInsufficientStock, batchID)
	}
	var after int64
	if err := q.QueryRowContext(ctx, `SELECT quantity FROM batches WHERE id = ?`, batchID).Scan(&after); err != nil {
		return 0, mapErr(err, "read stock")
	}
	return after, nil
}

func SetBatchStatus(ctx context.Context, q DBTX, id int64, status domain.BatchStatus, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE batches SET status = ?, updated_at = ? WHERE id = ?`, string(status), ts(now), id)
	return affected(res, err, "update batch status")
}

func SetBatchPrice(ctx context.Context, q DBTX, id int64, price money.Money, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE batches SET unit_price = ?, updated_at = ? WHERE id = ?`, int64(price), ts(now), id)
	return affected(res, err, "update batch price")
}

// ---- stock movements -------------------------------------------------------

func InsertMovement(ctx context.Context, q DBTX, m domain.StockMovement, now time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO stock_movements (batch_id, medicine_id, kind, quantity_delta, quantity_after,
		ref_type, ref_id, reason, user_id, created_at) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		m.BatchID, m.MedicineID, string(m.Kind), m.QuantityDelta, m.QuantityAfter, m.RefType, m.RefID, m.Reason, m.UserID, ts(now))
	return mapErr(err, "record stock movement")
}

type MovementFilter struct {
	From, To   time.Time
	MedicineID int64
	BatchID    int64
	Kind       domain.MovementKind
	Limit      int
	NoLimit    bool
}

func ListMovements(ctx context.Context, q DBTX, f MovementFilter) ([]domain.StockMovement, error) {
	query := `SELECT s.id, s.batch_id, s.medicine_id, s.kind, s.quantity_delta, s.quantity_after, s.ref_type, s.ref_id, s.reason,
		s.user_id, COALESCE(u.username, ''), s.created_at, m.name, b.batch_no
		FROM stock_movements s
		JOIN medicines m ON m.id = s.medicine_id JOIN batches b ON b.id = s.batch_id
		LEFT JOIN users u ON u.id = s.user_id WHERE 1=1`
	var args []any
	if !f.From.IsZero() {
		query += ` AND s.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND s.created_at < ?`
		args = append(args, ts(f.To))
	}
	if f.MedicineID > 0 {
		query += ` AND s.medicine_id = ?`
		args = append(args, f.MedicineID)
	}
	if f.BatchID > 0 {
		query += ` AND s.batch_id = ?`
		args = append(args, f.BatchID)
	}
	if f.Kind != "" {
		query += ` AND s.kind = ?`
		args = append(args, string(f.Kind))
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
		return nil, mapErr(err, "list stock movements")
	}
	defer rows.Close()
	var out []domain.StockMovement
	for rows.Next() {
		var s domain.StockMovement
		var kind, created string
		if err := rows.Scan(&s.ID, &s.BatchID, &s.MedicineID, &kind, &s.QuantityDelta, &s.QuantityAfter, &s.RefType, &s.RefID,
			&s.Reason, &s.UserID, &s.Username, &created, &s.MedicineName, &s.BatchNo); err != nil {
			return nil, mapErr(err, "list stock movements")
		}
		s.Kind = domain.MovementKind(kind)
		s.CreatedAt = parseTS(created)
		out = append(out, s)
	}
	return out, rows.Err()
}
