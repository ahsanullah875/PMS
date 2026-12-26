package application

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"pharmacy-pos/internal/infrastructure/backup"
	"pharmacy-pos/internal/infrastructure/database"
)

func TestAutoBackupCreatesOncePerDayAndHonoursSettings(t *testing.T) {
	e := newEnv(t)
	dir := filepath.Join(e.dir, "backups")

	res, err := e.app.AutoBackup(e.ctx)
	must(t, err)
	if !res.Created || res.Skipped || filepath.Base(res.Path) != "auto-20261022-100000.db" {
		t.Fatalf("first automatic backup = %+v", res)
	}
	if err := backup.Verify(e.ctx, res.Path); err != nil {
		t.Fatalf("automatic backup must verify: %v", err)
	}
	if n := e.count(`SELECT COUNT(*) FROM audit_logs WHERE action = 'backup.auto_created'`); n != 1 {
		t.Fatalf("automatic backup audit rows = %d, want 1", n)
	}

	// The same day is skipped, including after more data is entered.
	res2, err := e.app.AutoBackup(e.ctx)
	must(t, err)
	if res2.Created || !res2.Skipped || res2.Path != res.Path || res2.Removed != 0 {
		t.Fatalf("same-day automatic backup = %+v", res2)
	}

	// A new day creates a new automatic backup.
	e.clock.t = e.clock.t.AddDate(0, 0, 1)
	res3, err := e.app.AutoBackup(e.ctx)
	must(t, err)
	if !res3.Created || filepath.Base(res3.Path) != "auto-20261023-100000.db" {
		t.Fatalf("next-day automatic backup = %+v", res3)
	}

	// Retention follows the setting, keeps only automatic backups, and never
	// removes a manual backup.
	e.jump(e.clock.t)
	s, err := e.app.GetSettings(e.ctx, e.admin)
	must(t, err)
	s.AutoBackupKeep = 1
	must(t, e.app.SaveSettings(e.ctx, e.admin, s))
	manual, err := e.app.CreateBackup(e.ctx, e.admin)
	must(t, err)
	for i := 0; i < 2; i++ {
		e.clock.t = e.clock.t.AddDate(0, 0, 1)
		r, err := e.app.AutoBackup(e.ctx)
		must(t, err)
		if !r.Created {
			t.Fatalf("expected a new automatic backup on day %d: %+v", i+1, r)
		}
		if wantRemoved := 2 - i; r.Removed != wantRemoved {
			t.Fatalf("day %d should remove %d old automatic backups: %+v", i+1, wantRemoved, r)
		}
	}
	list, err := backup.List(dir)
	must(t, err)
	if len(list) != 2 {
		t.Fatalf("backup folder should hold one manual and one automatic backup: %v", list)
	}
	if filepath.Base(list[0]) != "auto-20261025-100000.db" || list[1] != manual {
		t.Fatalf("unexpected backups after retention: %v", list)
	}

	// Disabling automatic backups stops new ones.
	e.jump(e.clock.t)
	s, err = e.app.GetSettings(e.ctx, e.admin)
	must(t, err)
	s.AutoBackupEnabled = false
	must(t, e.app.SaveSettings(e.ctx, e.admin, s))
	e.clock.t = e.clock.t.AddDate(0, 0, 1)
	res, err = e.app.AutoBackup(e.ctx)
	must(t, err)
	if res.Created || res.Skipped || res.Path != "" {
		t.Fatalf("disabled automatic backup still ran: %+v", res)
	}
}

func TestAutoBackupUsesConfiguredFolder(t *testing.T) {
	e := newEnv(t)
	custom := t.TempDir()
	s, err := e.app.GetSettings(e.ctx, e.admin)
	must(t, err)
	s.BackupDir = custom
	must(t, e.app.SaveSettings(e.ctx, e.admin, s))

	res, err := e.app.AutoBackup(e.ctx)
	must(t, err)
	if !res.Created || filepath.Dir(res.Path) != custom {
		t.Fatalf("automatic backup should go to the configured folder: %+v", res)
	}
	if list, _ := backup.List(filepath.Join(e.dir, "backups")); len(list) != 0 {
		t.Fatalf("default folder should stay empty: %v", list)
	}
}

func TestAutoBackupDoesNothingBeforeSetup(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "pharmacy.db")
	db, err := database.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	clock := &fakeClock{t: time.Date(2026, 10, 22, 10, 0, 0, 0, time.UTC)}
	app := New(db, Options{Now: clock.Now, Location: time.UTC, DataDir: dir, DBPath: dbPath})
	res, err := app.AutoBackup(context.Background())
	must(t, err)
	if res.Created || res.Skipped || res.Path != "" {
		t.Fatalf("automatic backup ran before setup: %+v", res)
	}
	if list, err := backup.List(filepath.Join(dir, "backups")); err != nil || len(list) != 0 {
		t.Fatalf("backup folder should stay empty before setup: %v err=%v", list, err)
	}
}
