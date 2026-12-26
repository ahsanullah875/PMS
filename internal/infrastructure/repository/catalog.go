package repository

import (
	"context"
	"strings"
	"time"

	"pharmacy-pos/internal/domain"
)

// ---- medicines -------------------------------------------------------------

const medCols = `id, name, generic_name, brand, strength, dosage_form, barcode, stock_unit,
	units_per_pack, pack_name, reorder_threshold, active, created_at, updated_at`

func scanMedicine(r interface{ Scan(...any) error }) (domain.Medicine, error) {
	var m domain.Medicine
	var active int
	var created, updated string
	err := r.Scan(&m.ID, &m.Name, &m.GenericName, &m.Brand, &m.Strength, &m.DosageForm, &m.Barcode, &m.StockUnit,
		&m.UnitsPerPack, &m.PackName, &m.ReorderThreshold, &active, &created, &updated)
	m.Active = active == 1
	m.CreatedAt, m.UpdatedAt = parseTS(created), parseTS(updated)
	return m, err
}

func InsertMedicine(ctx context.Context, q DBTX, m *domain.Medicine, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO medicines (name, generic_name, brand, strength, dosage_form, barcode, stock_unit,
		units_per_pack, pack_name, reorder_threshold, active, created_at, updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.Name, m.GenericName, m.Brand, m.Strength, m.DosageForm, m.Barcode, m.StockUnit,
		m.UnitsPerPack, m.PackName, m.ReorderThreshold, b2i(m.Active), ts(now), ts(now))
	if err != nil {
		return mapErr(err, "save medicine (barcode may already be used by an active medicine)")
	}
	m.ID, _ = res.LastInsertId()
	m.CreatedAt, m.UpdatedAt = now, now
	return nil
}

func UpdateMedicine(ctx context.Context, q DBTX, m domain.Medicine, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE medicines SET name=?, generic_name=?, brand=?, strength=?, dosage_form=?, barcode=?,
		stock_unit=?, units_per_pack=?, pack_name=?, reorder_threshold=?, updated_at=? WHERE id=?`,
		m.Name, m.GenericName, m.Brand, m.Strength, m.DosageForm, m.Barcode, m.StockUnit,
		m.UnitsPerPack, m.PackName, m.ReorderThreshold, ts(now), m.ID)
	return affected(res, err, "update medicine (barcode may already be used by an active medicine)")
}

func SetMedicineActive(ctx context.Context, q DBTX, id int64, active bool, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE medicines SET active=?, updated_at=? WHERE id=?`, b2i(active), ts(now), id)
	return affected(res, err, "archive medicine (its barcode may now belong to another active medicine)")
}

func GetMedicine(ctx context.Context, q DBTX, id int64) (domain.Medicine, error) {
	m, err := scanMedicine(q.QueryRowContext(ctx, `SELECT `+medCols+` FROM medicines WHERE id = ?`, id))
	return m, mapErr(err, "medicine")
}

// GetActiveMedicineByBarcode is used by barcode scanners at the till.
func GetActiveMedicineByBarcode(ctx context.Context, q DBTX, barcode string) (domain.Medicine, error) {
	m, err := scanMedicine(q.QueryRowContext(ctx, `SELECT `+medCols+` FROM medicines WHERE barcode = ? AND barcode <> '' AND active = 1`, barcode))
	return m, mapErr(err, "medicine with that barcode")
}

type MedicineFilter struct {
	Search          string // matches name, generic name, brand or barcode
	IncludeArchived bool
	Limit           int
}

// MedicineStock is a medicine plus its current stock figures.
type MedicineStock struct {
	domain.Medicine
	SellableQty int64 // available, unexpired units
	TotalQty    int64 // every unit on hand, including quarantine/expired/recalled
}

// ListMedicines returns medicines with stock totals. `today` (YYYY-MM-DD)
// decides which batches count as sellable.
func ListMedicines(ctx context.Context, q DBTX, f MedicineFilter, today time.Time) ([]MedicineStock, error) {
	query := `SELECT m.id, m.name, m.generic_name, m.brand, m.strength, m.dosage_form, m.barcode, m.stock_unit,
		m.units_per_pack, m.pack_name, m.reorder_threshold, m.active, m.created_at, m.updated_at,
		COALESCE(SUM(CASE WHEN b.status = 'available' AND b.expiry_date >= ? THEN b.quantity ELSE 0 END), 0),
		COALESCE(SUM(b.quantity), 0)
		FROM medicines m LEFT JOIN batches b ON b.medicine_id = m.id WHERE 1=1`
	args := []any{dateStr(today)}
	if !f.IncludeArchived {
		query += ` AND m.active = 1`
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		p := likePattern(s)
		query += ` AND (m.name LIKE ? ESCAPE '\' OR m.generic_name LIKE ? ESCAPE '\' OR m.brand LIKE ? ESCAPE '\' OR m.barcode LIKE ? ESCAPE '\')`
		args = append(args, p, p, p, p)
	}
	if f.Limit <= 0 {
		f.Limit = 1000
	}
	query += ` GROUP BY m.id ORDER BY m.name COLLATE NOCASE LIMIT ?`
	args = append(args, f.Limit)
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list medicines")
	}
	defer rows.Close()
	var out []MedicineStock
	for rows.Next() {
		var ms MedicineStock
		var active int
		var created, updated string
		m := &ms.Medicine
		if err := rows.Scan(&m.ID, &m.Name, &m.GenericName, &m.Brand, &m.Strength, &m.DosageForm, &m.Barcode, &m.StockUnit,
			&m.UnitsPerPack, &m.PackName, &m.ReorderThreshold, &active, &created, &updated, &ms.SellableQty, &ms.TotalQty); err != nil {
			return nil, mapErr(err, "list medicines")
		}
		m.Active = active == 1
		m.CreatedAt, m.UpdatedAt = parseTS(created), parseTS(updated)
		out = append(out, ms)
	}
	return out, rows.Err()
}

// ---- suppliers -------------------------------------------------------------

const supCols = `id, name, contact_person, phone, email, address, notes, active, created_at, updated_at`

func scanSupplier(r interface{ Scan(...any) error }) (domain.Supplier, error) {
	var s domain.Supplier
	var active int
	var created, updated string
	err := r.Scan(&s.ID, &s.Name, &s.ContactPerson, &s.Phone, &s.Email, &s.Address, &s.Notes, &active, &created, &updated)
	s.Active = active == 1
	s.CreatedAt, s.UpdatedAt = parseTS(created), parseTS(updated)
	return s, err
}

func InsertSupplier(ctx context.Context, q DBTX, s *domain.Supplier, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO suppliers (name, contact_person, phone, email, address, notes, active, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`, s.Name, s.ContactPerson, s.Phone, s.Email, s.Address, s.Notes, b2i(s.Active), ts(now), ts(now))
	if err != nil {
		return mapErr(err, "save supplier")
	}
	s.ID, _ = res.LastInsertId()
	s.CreatedAt, s.UpdatedAt = now, now
	return nil
}

func UpdateSupplier(ctx context.Context, q DBTX, s domain.Supplier, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE suppliers SET name=?, contact_person=?, phone=?, email=?, address=?, notes=?, updated_at=? WHERE id=?`,
		s.Name, s.ContactPerson, s.Phone, s.Email, s.Address, s.Notes, ts(now), s.ID)
	return affected(res, err, "update supplier")
}

func SetSupplierActive(ctx context.Context, q DBTX, id int64, active bool, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE suppliers SET active=?, updated_at=? WHERE id=?`, b2i(active), ts(now), id)
	return affected(res, err, "archive supplier")
}

func GetSupplier(ctx context.Context, q DBTX, id int64) (domain.Supplier, error) {
	s, err := scanSupplier(q.QueryRowContext(ctx, `SELECT `+supCols+` FROM suppliers WHERE id = ?`, id))
	return s, mapErr(err, "supplier")
}

func ListSuppliers(ctx context.Context, q DBTX, search string, includeArchived bool) ([]domain.Supplier, error) {
	query := `SELECT ` + supCols + ` FROM suppliers WHERE 1=1`
	var args []any
	if !includeArchived {
		query += ` AND active = 1`
	}
	if s := strings.TrimSpace(search); s != "" {
		p := likePattern(s)
		query += ` AND (name LIKE ? ESCAPE '\' OR contact_person LIKE ? ESCAPE '\' OR phone LIKE ? ESCAPE '\' OR address LIKE ? ESCAPE '\')`
		args = append(args, p, p, p, p)
	}
	query += ` ORDER BY name COLLATE NOCASE`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list suppliers")
	}
	defer rows.Close()
	var out []domain.Supplier
	for rows.Next() {
		s, err := scanSupplier(rows)
		if err != nil {
			return nil, mapErr(err, "list suppliers")
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
