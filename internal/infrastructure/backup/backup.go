// Package backup creates, verifies and restores copies of the SQLite database.
//
// Safety rules:
//   - A backup never overwrites an existing file.
//   - Every backup is verified (SQLite integrity check) right after creation.
//   - A restore verifies the backup first, keeps a safety copy of the current
//     database, and swaps the files atomically. The current database is never
//     deleted until the replacement is in place.
//   - The running application cannot replace its own open database file, so
//     the app records a "pending restore" and applies it at the next start,
//     before the database is opened.
package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"

	"pharmacy-pos/internal/infrastructure/database"
)

const (
	filePrefix  = "pharmacy-pos-"
	autoPrefix  = "auto-"
	fileSuffix  = ".db"
	pendingName = "restore.pending"
)

// Create writes a consistent snapshot of the live database into dir using
// SQLite's VACUUM INTO (safe while the app is running) and verifies it.
func Create(ctx context.Context, db *sql.DB, dir string, now time.Time) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create backup folder: %w", err)
	}
	dest := filepath.Join(dir, filePrefix+now.Format("20060102-150405")+fileSuffix)
	if _, err := os.Stat(dest); err == nil {
		return "", fmt.Errorf("a backup named %s already exists; wait a second and try again", filepath.Base(dest))
	}
	if err := snapshot(ctx, db, dest); err != nil {
		return "", err
	}
	return dest, nil
}

// AutoResult describes what AutoCreate did.
type AutoResult struct {
	Path    string   // the new backup, or the existing backup for that day when Skipped
	Skipped bool     // true when an automatic backup for that local day already exists
	Removed []string // old automatic backups deleted by the retention policy
}

// AutoCreate makes at most one verified automatic backup per local calendar
// day. The newest `keep` automatic backups are retained; older automatic
// backups are deleted, while manual backups (pharmacy-pos-*.db) are never
// touched. If an automatic backup for the same day already exists it is
// returned with Skipped set. When a new backup was written but old automatic
// backups could not be cleaned up, the returned result still holds the new
// Path together with the cleanup error.
func AutoCreate(ctx context.Context, db *sql.DB, dir string, now time.Time, keep int) (AutoResult, error) {
	if keep < 1 {
		keep = 1
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return AutoResult{}, fmt.Errorf("create backup folder: %w", err)
	}
	existing, err := autoBackups(dir)
	if err != nil {
		return AutoResult{}, err
	}
	dayPrefix := autoPrefix + now.Format("20060102") + "-"
	for _, p := range existing {
		if strings.HasPrefix(filepath.Base(p), dayPrefix) {
			return AutoResult{Path: p, Skipped: true}, nil
		}
	}
	dest := filepath.Join(dir, autoPrefix+now.Format("20060102-150405")+fileSuffix)
	if _, err := os.Stat(dest); err == nil {
		return AutoResult{Path: dest, Skipped: true}, nil
	}
	if err := snapshot(ctx, db, dest); err != nil {
		return AutoResult{}, err
	}
	res := AutoResult{Path: dest}
	all, err := autoBackups(dir)
	if err != nil {
		return res, fmt.Errorf("automatic backup was created, but old automatic backups could not be listed: %w", err)
	}
	var pruneErrs []error
	for i := keep; i < len(all); i++ {
		if err := os.Remove(all[i]); err != nil && !errors.Is(err, os.ErrNotExist) {
			pruneErrs = append(pruneErrs, fmt.Errorf("remove %s: %w", filepath.Base(all[i]), err))
			continue
		}
		res.Removed = append(res.Removed, all[i])
	}
	if len(pruneErrs) > 0 {
		return res, fmt.Errorf("automatic backup was created, but old automatic backups could not be removed: %w", errors.Join(pruneErrs...))
	}
	return res, nil
}

// snapshot writes a verified backup to dest, which must not already exist.
func snapshot(ctx context.Context, db *sql.DB, dest string) error {
	_, statErr := os.Stat(dest)
	existed := statErr == nil
	// Quote the path for SQL (single quotes doubled).
	quoted := strings.ReplaceAll(filepath.ToSlash(dest), "'", "''")
	if _, err := db.ExecContext(ctx, "VACUUM INTO '"+quoted+"'"); err != nil {
		if !existed {
			_ = os.Remove(dest)
		}
		return fmt.Errorf("write backup: %w", err)
	}
	if err := Verify(ctx, dest); err != nil {
		if !existed {
			_ = os.Remove(dest)
		}
		return fmt.Errorf("the new backup failed verification and was discarded: %w", err)
	}
	_ = os.Chmod(dest, 0o600)
	return nil
}

func autoBackups(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list automatic backups: %w", err)
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasPrefix(n, autoPrefix) && strings.HasSuffix(n, fileSuffix) {
			out = append(out, filepath.Join(dir, n))
		}
	}
	sortBackupsNewestFirst(out)
	return out, nil
}

// Verify opens a database file read-only and checks that it is a healthy
// pharmacy database: SQLite integrity check, foreign-key check, and a schema
// version this build understands.
func Verify(ctx context.Context, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("backup file not found: %w", err)
	}
	q := url.Values{}
	q.Set("mode", "ro")
	db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	var res string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&res); err != nil {
		return fmt.Errorf("this file is not a valid database: %w", err)
	}
	if res != "ok" {
		return fmt.Errorf("integrity check failed: %s", res)
	}
	rows, err := db.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return fmt.Errorf("foreign key check: %w", err)
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign key check found inconsistent records")
	}
	ver, err := database.SchemaVersion(ctx, db)
	if err != nil {
		return errors.New("this file is not a Pharmacy POS database")
	}
	if ver < 1 {
		return errors.New("this file is not a Pharmacy POS database")
	}
	if ver > database.LatestVersion() {
		return fmt.Errorf("this backup was made by a newer version of the application (schema %d > %d)", ver, database.LatestVersion())
	}
	return nil
}

// List returns manual and automatic backup files in dir, newest first.
func List(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() && strings.HasSuffix(n, fileSuffix) &&
			(strings.HasPrefix(n, filePrefix) || strings.HasPrefix(n, autoPrefix)) {
			out = append(out, filepath.Join(dir, n))
		}
	}
	sortBackupsNewestFirst(out)
	return out, nil
}

func sortBackupsNewestFirst(paths []string) {
	sort.SliceStable(paths, func(i, j int) bool {
		ti, oki := backupTime(paths[i])
		tj, okj := backupTime(paths[j])
		if oki && okj && !ti.Equal(tj) {
			return ti.After(tj)
		}
		if oki != okj {
			return oki
		}
		return filepath.Base(paths[i]) > filepath.Base(paths[j])
	})
}

// backupTime parses the timestamp in a manual or automatic backup file name.
func backupTime(path string) (time.Time, bool) {
	name := strings.TrimSuffix(filepath.Base(path), fileSuffix)
	switch {
	case strings.HasPrefix(name, filePrefix):
		name = strings.TrimPrefix(name, filePrefix)
	case strings.HasPrefix(name, autoPrefix):
		name = strings.TrimPrefix(name, autoPrefix)
	default:
		return time.Time{}, false
	}
	t, err := time.Parse("20060102-150405", name)
	return t, err == nil
}

// Restore replaces the database file at dbPath with the backup. The database
// must NOT be open. It returns the path of the safety copy of the database
// that was replaced (empty if there was none).
func Restore(ctx context.Context, backupPath, dbPath string, now time.Time) (string, error) {
	if err := Verify(ctx, backupPath); err != nil {
		return "", fmt.Errorf("backup rejected, nothing was changed: %w", err)
	}
	dir := filepath.Dir(dbPath)
	tmp := dbPath + ".restore-tmp"
	if err := copyFile(backupPath, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("copy backup: %w", err)
	}
	if err := Verify(ctx, tmp); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("copied backup failed verification, nothing was changed: %w", err)
	}
	var safety string
	if _, statErr := os.Stat(dbPath); statErr == nil {
		var pathErr error
		safety, pathErr = uniqueSafetyPath(dir, now)
		if pathErr != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("could not prepare a safety copy path: %w", pathErr)
		}
		if err := keepSafetyCopy(ctx, dbPath, safety); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("could not keep a safety copy of the current database: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("inspect current database: %w", statErr)
	}
	// Remove -shm first because it can be regenerated from the WAL; removing
	// -wal last means a failed removal leaves the old database recoverable.
	for _, suffix := range []string{"-shm", "-wal"} {
		if err := os.Remove(dbPath + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(tmp)
			return safety, fmt.Errorf("remove stale %s: %w (previous database kept at %s)", suffix, err, safety)
		}
	}
	if err := os.Rename(tmp, dbPath); err != nil {
		_ = os.Remove(tmp)
		return safety, fmt.Errorf("put restored database in place: %w (your previous database is safe at %s)", err, safety)
	}
	if err := Verify(ctx, dbPath); err != nil {
		return safety, fmt.Errorf("restored database failed verification: %w (previous database kept at %s)", err, safety)
	}
	_ = os.Chmod(dbPath, 0o600)
	return safety, nil
}

// keepSafetyCopy saves a self-contained snapshot of the database being
// replaced, including committed transactions that still live in the WAL. If
// SQLite cannot read the current database (for example because it is already
// corrupt), the raw files and any WAL/SHM sidecars are preserved instead.
func keepSafetyCopy(ctx context.Context, dbPath, safety string) error {
	if err := snapshotPath(ctx, dbPath, safety); err == nil {
		return nil
	}
	for _, path := range []string{safety, safety + "-wal", safety + "-shm"} {
		_ = os.Remove(path)
	}
	var made []string
	cleanup := func() {
		for _, path := range made {
			_ = os.Remove(path)
		}
	}
	if err := copyFileExclusive(dbPath, safety); err != nil {
		return err
	}
	made = append(made, safety)
	for _, suffix := range []string{"-wal", "-shm"} {
		src := dbPath + suffix
		if _, err := os.Stat(src); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			cleanup()
			return err
		}
		dst := safety + suffix
		if err := copyFileExclusive(src, dst); err != nil {
			cleanup()
			return err
		}
		made = append(made, dst)
	}
	return nil
}

// snapshotPath writes and verifies a SQLite snapshot of srcPath at dest.
func snapshotPath(ctx context.Context, srcPath, dest string) error {
	q := url.Values{}
	q.Set("mode", "rw")
	q.Set("_busy_timeout", "5000")
	db, err := sql.Open("sqlite3", "file:"+filepath.ToSlash(srcPath)+"?"+q.Encode())
	if err != nil {
		return err
	}
	defer db.Close()
	return snapshot(ctx, db, dest)
}

// SchedulePending records that the given backup must be restored at the next
// start. The backup is verified first so a bad file is rejected immediately.
func SchedulePending(ctx context.Context, dataDir, backupPath string) error {
	if err := Verify(ctx, backupPath); err != nil {
		return err
	}
	abs, err := filepath.Abs(backupPath)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, pendingName), []byte(abs), 0o600)
}

// ApplyPending is called at startup BEFORE the database is opened. If a
// restore is pending it performs it. It returns whether a restore happened and
// where the safety copy was written. The marker is removed in every case so a
// failing restore cannot loop forever; the error is reported to the user.
func ApplyPending(ctx context.Context, dataDir, dbPath string, now time.Time) (applied bool, safety string, err error) {
	marker := filepath.Join(dataDir, pendingName)
	data, rerr := os.ReadFile(marker)
	if errors.Is(rerr, os.ErrNotExist) {
		return false, "", nil
	}
	if rerr != nil {
		return false, "", rerr
	}
	_ = os.Remove(marker)
	safety, err = Restore(ctx, strings.TrimSpace(string(data)), dbPath, now)
	return err == nil, safety, err
}

func uniqueSafetyPath(dir string, now time.Time) (string, error) {
	base := "before-restore-" + now.Format("20060102-150405")
	for i := 0; i < 100; i++ {
		name := base + fileSuffix
		if i > 0 {
			name = fmt.Sprintf("%s-%d%s", base, i, fileSuffix)
		}
		p := filepath.Join(dir, name)
		if _, err := os.Stat(p); errors.Is(err, os.ErrNotExist) {
			return p, nil
		}
	}
	return "", errors.New("too many safety copies created in the same second")
}

func copyFile(src, dst string) error {
	return copyFileWithFlags(src, dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY)
}

func copyFileExclusive(src, dst string) error {
	return copyFileWithFlags(src, dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
}

func copyFileWithFlags(src, dst string, flags int) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, flags, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
