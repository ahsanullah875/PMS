package backup

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pharmacy-pos/internal/infrastructure/database"
)

var ctx = context.Background()

func newDB(t *testing.T, name string) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return db, path
}

func setPharmacy(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	if _, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('pharmacy_name', ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, name); err != nil {
		t.Fatal(err)
	}
}

func pharmacyName(t *testing.T, path string) string {
	t.Helper()
	db, err := database.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key='pharmacy_name'`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

var t0 = time.Date(2026, 10, 22, 15, 30, 0, 0, time.UTC)

func TestCreateBackupIsVerifiedAndComplete(t *testing.T) {
	db, _ := newDB(t, "live.db")
	defer db.Close()
	setPharmacy(t, db, "Original")
	dir := filepath.Join(t.TempDir(), "backups")

	path, err := Create(ctx, db, dir, t0)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(path) != "pharmacy-pos-20261022-153000.db" {
		t.Fatalf("unexpected file name %s", path)
	}
	if err := Verify(ctx, path); err != nil {
		t.Fatalf("fresh backup must verify: %v", err)
	}
	if got := pharmacyName(t, path); got != "Original" {
		t.Fatalf("backup content = %q", got)
	}
	// A second backup in the same second must NOT overwrite the first.
	if _, err := Create(ctx, db, dir, t0); err == nil {
		t.Fatal("backup must refuse to overwrite an existing file")
	}
	if got := pharmacyName(t, path); got != "Original" {
		t.Fatal("existing backup was damaged")
	}
	// Listing finds it.
	if _, err = Create(ctx, db, dir, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	list, err := List(dir)
	if err != nil || len(list) != 2 || !strings.Contains(list[0], "153100") {
		t.Fatalf("list newest first = %v, %v", list, err)
	}
	if l, err := List(filepath.Join(dir, "missing")); err != nil || len(l) != 0 {
		t.Fatalf("missing folder should list nothing: %v %v", l, err)
	}
}

func TestAutoCreateOncePerDayAndRetention(t *testing.T) {
	db, _ := newDB(t, "live.db")
	defer db.Close()
	dir := filepath.Join(t.TempDir(), "backups")

	setPharmacy(t, db, "manual-original")
	manual, err := Create(ctx, db, dir, t0.Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}

	setPharmacy(t, db, "day one")
	r1, err := AutoCreate(ctx, db, dir, t0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if r1.Skipped || filepath.Base(r1.Path) != "auto-20261022-153000.db" {
		t.Fatalf("first automatic backup: %+v", r1)
	}
	if err := Verify(ctx, r1.Path); err != nil {
		t.Fatalf("automatic backup must verify: %v", err)
	}
	if got := pharmacyName(t, r1.Path); got != "day one" {
		t.Fatalf("automatic backup content = %q", got)
	}

	// A second attempt on the same local day is skipped and writes nothing.
	setPharmacy(t, db, "changed later that day")
	r2, err := AutoCreate(ctx, db, dir, t0.Add(6*time.Hour), 2)
	if err != nil || !r2.Skipped || r2.Path != r1.Path {
		t.Fatalf("same day must be skipped: %+v err=%v", r2, err)
	}
	if got := pharmacyName(t, r1.Path); got != "day one" {
		t.Fatalf("skipped automatic backup changed the backup: %q", got)
	}

	// Three more days with keep=2: only the newest two automatic backups remain.
	var last AutoResult
	for i := 1; i <= 3; i++ {
		setPharmacy(t, db, fmt.Sprintf("day %d", i+1))
		last, err = AutoCreate(ctx, db, dir, t0.AddDate(0, 0, i), 2)
		if err != nil {
			t.Fatalf("day %d: %v", i, err)
		}
	}
	if filepath.Base(last.Path) != "auto-20261025-153000.db" {
		t.Fatalf("latest automatic backup = %s", last.Path)
	}
	auto, err := autoBackups(dir)
	if err != nil || len(auto) != 2 {
		t.Fatalf("automatic backups after retention = %v, err=%v", auto, err)
	}
	if filepath.Base(auto[0]) != "auto-20261025-153000.db" || filepath.Base(auto[1]) != "auto-20261024-153000.db" {
		t.Fatalf("retained automatic backups = %v", auto)
	}
	if _, err := os.Stat(manual); err != nil {
		t.Fatalf("manual backup was touched by automatic retention: %v", err)
	}

	// The list mixes manual and automatic backups in true chronological order.
	list, err := List(dir)
	if err != nil || len(list) != 3 {
		t.Fatalf("combined backup list = %v, err=%v", list, err)
	}
	if filepath.Base(list[0]) != "auto-20261025-153000.db" ||
		filepath.Base(list[1]) != "auto-20261024-153000.db" ||
		filepath.Base(list[2]) != filepath.Base(manual) {
		t.Fatalf("backup list is not newest first across manual and automatic backups: %v", list)
	}
}

func TestAutoCreateKeepsAtLeastOneAndVerifies(t *testing.T) {
	db, _ := newDB(t, "live.db")
	defer db.Close()
	dir := filepath.Join(t.TempDir(), "backups")
	if _, err := Create(ctx, db, dir, t0); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for i := 0; i < 3; i++ {
		r, err := AutoCreate(ctx, db, dir, t0.AddDate(0, 0, i), 0) // 0 is treated as 1
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, r.Path)
	}
	auto, err := autoBackups(dir)
	if err != nil || len(auto) != 1 || auto[0] != paths[2] {
		t.Fatalf("keep<1 must retain exactly the newest automatic backup: %v err=%v", auto, err)
	}
	if err := Verify(ctx, auto[0]); err != nil {
		t.Fatalf("retained backup must verify: %v", err)
	}
	list, err := List(dir)
	if err != nil || len(list) != 2 {
		t.Fatalf("manual backup must survive: %v err=%v", list, err)
	}
}

func TestVerifyRejectsBadFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	garbage := write("garbage.db", strings.Repeat("this is not a database. ", 200))
	empty := write("empty.db", "")

	if err := Verify(ctx, filepath.Join(dir, "nope.db")); err == nil {
		t.Error("missing file accepted")
	}
	if err := Verify(ctx, garbage); err == nil {
		t.Error("garbage file accepted")
	}
	if err := Verify(ctx, empty); err == nil {
		t.Error("empty file accepted")
	}
	// A valid SQLite file that is not a pharmacy database.
	other := filepath.Join(dir, "other.db")
	o, err := sql.Open("sqlite3", other)
	if err != nil {
		t.Fatal(err)
	}
	o.Exec(`CREATE TABLE unrelated (x INTEGER)`)
	o.Close()
	if err := Verify(ctx, other); err == nil {
		t.Error("a foreign database was accepted")
	}
	// A pharmacy database claiming a newer schema than this build understands.
	db, path := newDB(t, "future.db")
	db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (999, 'future', 'x')`)
	db.Close()
	if err := Verify(ctx, path); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("newer schema must be rejected, got %v", err)
	}
}

func TestVerifyDetectsCorruption(t *testing.T) {
	db, path := newDB(t, "c.db")
	for i := 0; i < 300; i++ {
		db.Exec(`INSERT INTO settings (key, value) VALUES (?, ?)`, "k"+strings.Repeat("x", i%20)+string(rune('a'+i%26))+string(rune('a'+i/26)), strings.Repeat("v", 200))
	}
	db.Close()
	data, _ := os.ReadFile(path)
	// Damage the first b-tree page (page 1 starts at byte 100, after the file
	// header). The middle of the file can be an unused/freelist page after
	// schema rebuilds, and SQLite may legitimately not notice changes there.
	// Corrupting a page that holds the schema and data must always be caught.
	end := 100 + 2048
	if end > len(data) {
		end = len(data)
	}
	for i := 100; i < end; i++ {
		data[i] = 0xFF
	}
	bad := filepath.Join(t.TempDir(), "damaged.db")
	os.WriteFile(bad, data, 0o600)
	if err := Verify(ctx, bad); err == nil {
		t.Fatal("a damaged database file must fail verification")
	}
}

func TestRestoreReplacesDatabaseAndKeepsSafetyCopy(t *testing.T) {
	db, livePath := newDB(t, "live.db")
	setPharmacy(t, db, "Before")
	backupPath, err := Create(ctx, db, t.TempDir(), t0)
	if err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, db, "After the backup")
	db.Close() // the database must be closed to restore

	safety, err := Restore(ctx, backupPath, livePath, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got := pharmacyName(t, livePath); got != "Before" {
		t.Fatalf("restored database has %q", got)
	}
	if safety == "" {
		t.Fatal("a safety copy of the replaced database is required")
	}
	if got := pharmacyName(t, safety); got != "After the backup" {
		t.Fatalf("safety copy has %q; it must hold the data that was replaced", got)
	}
	if _, err := os.Stat(livePath + ".restore-tmp"); err == nil {
		t.Error("temporary file left behind")
	}
}

func TestRestoreSafetyCopyWithUncheckpointedWAL(t *testing.T) {
	dir := t.TempDir()
	livePath := filepath.Join(dir, "live.db")
	db, err := database.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	setPharmacy(t, db, "Baseline")
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, db, "Latest in WAL")
	walInfo, err := os.Stat(livePath + "-wal")
	if err != nil || walInfo.Size() == 0 {
		t.Fatalf("test did not produce a non-empty WAL: info=%v err=%v", walInfo, err)
	}

	// Copy the files while the connection is still open to simulate an abrupt
	// shutdown that left committed transactions in the WAL.
	crashDir := t.TempDir()
	crashPath := filepath.Join(crashDir, "live.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		src := livePath + suffix
		data, err := os.ReadFile(src)
		if err != nil {
			if suffix == "-shm" && errors.Is(err, os.ErrNotExist) {
				continue
			}
			t.Fatal(err)
		}
		if err := os.WriteFile(crashPath+suffix, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()

	srcDB, err := database.Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, srcDB, "Restored")
	goodBackup, err := Create(ctx, srcDB, t.TempDir(), t0)
	if err != nil {
		t.Fatal(err)
	}
	srcDB.Close()

	safety, err := Restore(ctx, goodBackup, crashPath, t0.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if got := pharmacyName(t, safety); got != "Latest in WAL" {
		t.Fatalf("safety copy lost WAL transactions: %q", got)
	}
	if got := pharmacyName(t, crashPath); got != "Restored" {
		t.Fatalf("restored database has %q", got)
	}
}

func TestRestoreKeepsRawSafetyCopyWhenCurrentDatabaseIsUnreadable(t *testing.T) {
	dir := t.TempDir()
	livePath := filepath.Join(dir, "broken.db")
	original := []byte("this is not a readable SQLite database")
	if err := os.WriteFile(livePath, original, 0o600); err != nil {
		t.Fatal(err)
	}
	srcDB, err := database.Open(filepath.Join(t.TempDir(), "source.db"))
	if err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, srcDB, "Fresh")
	goodBackup, err := Create(ctx, srcDB, t.TempDir(), t0)
	if err != nil {
		t.Fatal(err)
	}
	srcDB.Close()

	safety, err := Restore(ctx, goodBackup, livePath, t0)
	if err != nil {
		t.Fatal(err)
	}
	if got := pharmacyName(t, livePath); got != "Fresh" {
		t.Fatalf("restored database has %q", got)
	}
	if safety == "" {
		t.Fatal("a raw safety copy of an unreadable database is still required")
	}
	if got, err := os.ReadFile(safety); err != nil || !bytes.Equal(got, original) {
		t.Fatalf("raw safety copy changed the original file: err=%v got=%q", err, got)
	}
}

func TestRestoreOfBadBackupChangesNothing(t *testing.T) {
	db, livePath := newDB(t, "live.db")
	setPharmacy(t, db, "Precious")
	db.Close()
	bad := filepath.Join(t.TempDir(), "bad.db")
	os.WriteFile(bad, []byte("garbage garbage garbage garbage"), 0o600)

	if _, err := Restore(ctx, bad, livePath, t0); err == nil {
		t.Fatal("restoring a bad backup must fail")
	}
	if got := pharmacyName(t, livePath); got != "Precious" {
		t.Fatalf("live database damaged by a failed restore: %q", got)
	}
}

func TestRestoreWhenNoDatabaseExistsYet(t *testing.T) {
	src, _ := newDB(t, "src.db")
	setPharmacy(t, src, "Fresh")
	b, err := Create(ctx, src, t.TempDir(), t0)
	if err != nil {
		t.Fatal(err)
	}
	src.Close()
	target := filepath.Join(t.TempDir(), "new-computer.db")
	safety, err := Restore(ctx, b, target, t0)
	if err != nil || safety != "" {
		t.Fatalf("restore onto an empty machine: safety=%q err=%v", safety, err)
	}
	if got := pharmacyName(t, target); got != "Fresh" {
		t.Fatalf("got %q", got)
	}
}

func TestPendingRestoreAppliedAtStartup(t *testing.T) {
	dataDir := t.TempDir()
	livePath := filepath.Join(dataDir, "pharmacy.db")
	db, err := database.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, db, "Good state")
	b, err := Create(ctx, db, filepath.Join(dataDir, "backups"), t0)
	if err != nil {
		t.Fatal(err)
	}
	setPharmacy(t, db, "Bad state")
	db.Close()

	// Nothing pending: nothing happens.
	if applied, _, err := ApplyPending(ctx, dataDir, livePath, t0); applied || err != nil {
		t.Fatalf("no marker: applied=%v err=%v", applied, err)
	}
	// A bad backup is refused when scheduling, so no marker is written.
	if err := SchedulePending(ctx, dataDir, filepath.Join(dataDir, "missing.db")); err == nil {
		t.Fatal("scheduling a missing backup must fail")
	}
	if err := SchedulePending(ctx, dataDir, b); err != nil {
		t.Fatal(err)
	}
	applied, safety, err := ApplyPending(ctx, dataDir, livePath, t0.Add(time.Minute))
	if !applied || err != nil || safety == "" {
		t.Fatalf("applied=%v safety=%q err=%v", applied, safety, err)
	}
	if got := pharmacyName(t, livePath); got != "Good state" {
		t.Fatalf("after startup restore: %q", got)
	}
	// The marker is consumed: the restore is not repeated on the next start.
	if applied, _, _ := ApplyPending(ctx, dataDir, livePath, t0); applied {
		t.Fatal("restore ran twice")
	}

	// If the backup disappears between scheduling and startup, the marker is still removed.
	b2db, err := database.Open(livePath)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := Create(ctx, b2db, filepath.Join(dataDir, "backups"), t0.Add(time.Hour))
	b2db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := SchedulePending(ctx, dataDir, b2); err != nil {
		t.Fatal(err)
	}
	os.Remove(b2)
	if applied, _, err := ApplyPending(ctx, dataDir, livePath, t0); applied || err == nil {
		t.Fatalf("a vanished backup must be reported: applied=%v err=%v", applied, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, pendingName)); err == nil {
		t.Fatal("marker must be removed so a failing restore cannot loop")
	}
	if got := pharmacyName(t, livePath); got != "Good state" {
		t.Fatalf("a failed restore changed the database: %q", got)
	}
}
