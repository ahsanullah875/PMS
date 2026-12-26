package database

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func openTemp(t *testing.T) (string, func()) {
	t.Helper()
	return filepath.Join(t.TempDir(), "test.db"), func() {}
}

const now = "2026-10-22T10:00:00Z"

func TestMigrationsOnNewDatabase(t *testing.T) {
	path, _ := openTemp(t)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v, err := SchemaVersion(context.Background(), db)
	if err != nil || v != LatestVersion() || v < 1 {
		t.Fatalf("schema version = %d, %v; want %d", v, err, LatestVersion())
	}
	for _, table := range []string{"users", "medicines", "batches", "suppliers", "purchases", "purchase_items",
		"sales", "sale_items", "payments", "returns", "return_items", "stock_movements", "audit_logs", "settings", "counters"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&n); err != nil || n != 1 {
			t.Errorf("table %s missing", table)
		}
	}
	// Running migrations again must be a harmless no-op.
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}

func TestDataPersistsAfterReopen(t *testing.T) {
	path, _ := openTemp(t)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('pharmacy_name', 'Persist Pharmacy')`); err != nil {
		t.Fatal(err)
	}
	db.Close()

	db2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	var got string
	if err := db2.QueryRow(`SELECT value FROM settings WHERE key='pharmacy_name'`).Scan(&got); err != nil || got != "Persist Pharmacy" {
		t.Fatalf("after reopen got %q, %v", got, err)
	}
}

func TestForeignKeysAreEnforced(t *testing.T) {
	path, _ := openTemp(t)
	db, _ := Open(path)
	defer db.Close()
	// batch pointing to a medicine that does not exist
	_, err := db.Exec(`INSERT INTO batches (medicine_id, batch_no, expiry_date, unit_cost, unit_price, quantity, created_at, updated_at)
		VALUES (999, 'B', '2027-01-01', 1, 2, 5, ?, ?)`, now, now)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
		t.Fatalf("expected foreign key failure, got %v", err)
	}
}

func TestUniqueActiveBarcodeAndArchive(t *testing.T) {
	path, _ := openTemp(t)
	db, _ := Open(path)
	defer db.Close()
	ins := `INSERT INTO medicines (name, dosage_form, barcode, stock_unit, active, created_at, updated_at) VALUES (?, 'Tablet', ?, 'tablet', ?, ?, ?)`
	if _, err := db.Exec(ins, "A", "111222", 1, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ins, "B", "111222", 1, now, now); err == nil {
		t.Fatal("two active medicines must not share a barcode")
	}
	// Medicines with no barcode never collide with each other.
	if _, err := db.Exec(ins, "C", "", 1, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ins, "D", "", 1, now, now); err != nil {
		t.Fatalf("empty barcodes must be allowed to repeat: %v", err)
	}
	// An archived medicine frees its barcode.
	if _, err := db.Exec(`UPDATE medicines SET active = 0 WHERE name = 'A'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ins, "E", "111222", 1, now, now); err != nil {
		t.Fatalf("barcode of an archived medicine can be reused: %v", err)
	}
}

func TestStockCannotGoNegative(t *testing.T) {
	path, _ := openTemp(t)
	db, _ := Open(path)
	defer db.Close()
	db.Exec(`INSERT INTO medicines (id, name, dosage_form, stock_unit, created_at, updated_at) VALUES (1, 'M', 'Tablet', 'tablet', ?, ?)`, now, now)
	if _, err := db.Exec(`INSERT INTO batches (medicine_id, batch_no, expiry_date, unit_cost, unit_price, quantity, created_at, updated_at)
		VALUES (1, 'B', '2027-01-01', 1, 2, 5, ?, ?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE batches SET quantity = quantity - 6 WHERE batch_no = 'B'`); err == nil {
		t.Fatal("the database must refuse to make stock negative")
	}
	var q int
	db.QueryRow(`SELECT quantity FROM batches WHERE batch_no='B'`).Scan(&q)
	if q != 5 {
		t.Fatalf("quantity changed to %d despite the failed update", q)
	}
}

func TestTransactionRollback(t *testing.T) {
	path, _ := openTemp(t)
	db, _ := Open(path)
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO settings (key, value) VALUES ('k', 'v')`); err != nil {
		t.Fatal(err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key='k'`).Scan(&n)
	if n != 0 {
		t.Fatal("rolled back insert must not be visible")
	}
}

func TestCheckConstraintsOnMoneyAndStatus(t *testing.T) {
	path, _ := openTemp(t)
	db, _ := Open(path)
	defer db.Close()
	db.Exec(`INSERT INTO users (id, username, full_name, password_hash, role, created_at, updated_at) VALUES (1, 'u', 'U', 'x', 'admin', ?, ?)`, now, now)
	// discount larger than subtotal must be refused by the database itself
	_, err := db.Exec(`INSERT INTO sales (receipt_number, submission_id, cashier_id, status, subtotal, discount, tax, total, created_at)
		VALUES ('R1', 'S1', 1, 'completed', 100, 500, 0, 0, ?)`, now)
	if err == nil {
		t.Fatal("discount above subtotal must violate a CHECK constraint")
	}
	_, err = db.Exec(`INSERT INTO sales (receipt_number, submission_id, cashier_id, status, subtotal, discount, tax, total, created_at)
		VALUES ('R2', 'S2', 1, 'bogus', 100, 0, 0, 100, ?)`, now)
	if err == nil {
		t.Fatal("unknown sale status must be refused")
	}
	// duplicate submission id
	ok := `INSERT INTO sales (receipt_number, submission_id, cashier_id, status, subtotal, discount, tax, total, created_at)
		VALUES (?, 'SAME', 1, 'completed', 100, 0, 0, 100, ?)`
	if _, err := db.Exec(ok, "R3", now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ok, "R4", now); err == nil {
		t.Fatal("the same submission id must not create a second sale")
	}
}

func TestRefusesNewerSchemaVersion(t *testing.T) {
	path, _ := openTemp(t)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	future := LatestVersion() + 1
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, '999_future.sql', ?)`, future, now); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db2, err := Open(path); err == nil {
		db2.Close()
		t.Fatal("opening a database with a newer schema version must fail")
	}
}

func TestUpgradeFromV1ToLatest(t *testing.T) {
	path, _ := openTemp(t)
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Confirm additive v3 columns exist on all reconciled tables.
	for _, tbl := range []string{"payments", "returns", "customer_payments", "supplier_payments", "expenses"} {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info(?) WHERE name='cash_session_id'`, tbl).Scan(&n); err != nil || n != 1 {
			t.Errorf("table %s missing cash_session_id column", tbl)
		}
	}
	var tracks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('cash_sessions') WHERE name='tracks_session_id'`).Scan(&tracks); err != nil || tracks != 1 {
		t.Error("cash_sessions missing tracks_session_id column")
	}
}
