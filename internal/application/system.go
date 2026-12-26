package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/backup"
	"pharmacy-pos/internal/infrastructure/printing"
	"pharmacy-pos/internal/infrastructure/receipt"
	"pharmacy-pos/internal/infrastructure/repository"
)

// ---- settings --------------------------------------------------------------

// PublicSettings are readable before login (pharmacy name for the login screen).
func (a *App) PublicSettings(ctx context.Context) (domain.Settings, error) {
	s, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return s, err
	}
	return domain.Settings{PharmacyName: s.PharmacyName, CurrencySymbol: s.CurrencySymbol}, nil
}

// GetSettings returns the settings to any logged-in user (the till needs the
// currency, tax and discount limit).
func (a *App) GetSettings(ctx context.Context, token string) (domain.Settings, error) {
	if _, err := a.authorize(ctx, token, ""); err != nil {
		return domain.Settings{}, err
	}
	return repository.LoadSettings(ctx, a.db)
}

// SaveSettings validates and stores new settings (admin only). Settings can
// only tune display and limits; they cannot switch off stock or money checks.
func (a *App) SaveSettings(ctx context.Context, token string, s domain.Settings) error {
	actor, err := a.authorize(ctx, token, domain.PermSettingsManage)
	if err != nil {
		return err
	}
	s.Normalize()
	if err := s.Validate(); err != nil {
		return err
	}
	if s.BackupDir != "" {
		st, err := os.Stat(s.BackupDir)
		if err != nil || !st.IsDir() {
			return newValidation("the backup folder does not exist: %s", s.BackupDir)
		}
		probe, err := os.CreateTemp(s.BackupDir, ".pharmacy-pos-write-test-*")
		if err != nil {
			return newValidation("the backup folder is not writable: %s", s.BackupDir)
		}
		probeName := probe.Name()
		_ = probe.Close()
		_ = os.Remove(probeName)
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.SaveSettings(ctx, tx, s); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "settings.updated", "settings", 0,
			fmt.Sprintf("tax_enabled=%t tax_bp=%d cashier_discount_bp=%d", s.TaxEnabled, s.TaxRateBP, s.CashierMaxDiscountBP))
	})
}

// ---- receipts --------------------------------------------------------------

// ReceiptText renders the printable receipt of a sale.
func (a *App) ReceiptText(ctx context.Context, token string, saleID int64) (string, error) {
	sale, err := a.GetSale(ctx, token, saleID)
	if err != nil {
		return "", err
	}
	s, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return "", err
	}
	return receipt.Render(s, sale, a.opts.Location), nil
}

// SaveReceiptFile writes the receipt text to <data dir>/receipts and returns
// the path, so it can be opened and printed with any program.
func (a *App) SaveReceiptFile(ctx context.Context, token string, saleID int64) (string, error) {
	text, err := a.ReceiptText(ctx, token, saleID)
	if err != nil {
		return "", err
	}
	sale, err := repository.GetSale(ctx, a.db, saleID)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(a.opts.DataDir, "receipts")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, sale.ReceiptNumber+".txt")
	return path, os.WriteFile(path, []byte(text), 0o600)
}

// PrintReceipt saves the receipt text and sends it to the operating system's
// default printer. If no printer tool is available, the error explains how to
// fall back to saving and opening the receipt file.
func (a *App) PrintReceipt(ctx context.Context, token string, saleID int64) error {
	path, err := a.SaveReceiptFile(ctx, token, saleID)
	if err != nil {
		return err
	}
	return printing.PrintFileContext(ctx, path)
}

// ---- backup ----------------------------------------------------------------

// BackupDir is where backups go: the configured folder or <data dir>/backups.
func (a *App) BackupDir(ctx context.Context) (string, error) {
	s, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return "", err
	}
	if s.BackupDir != "" {
		return s.BackupDir, nil
	}
	return filepath.Join(a.opts.DataDir, "backups"), nil
}

// AutoBackupResult describes an automatic backup attempt.
type AutoBackupResult struct {
	Created bool
	Path    string
	Skipped bool
	Removed int
}

// AutoBackup keeps an automatic verified copy of the database, at most once
// per local calendar day, and prunes automatic backups beyond the configured
// limit. It needs no session because it runs at start and exit; manual backups
// are never deleted. Nothing is written before the first administrator exists.
func (a *App) AutoBackup(ctx context.Context) (AutoBackupResult, error) {
	s, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return AutoBackupResult{}, err
	}
	if !s.AutoBackupEnabled {
		return AutoBackupResult{}, nil
	}
	needsSetup, err := a.NeedsSetup(ctx)
	if err != nil {
		return AutoBackupResult{}, err
	}
	if needsSetup {
		return AutoBackupResult{}, nil
	}
	dir := filepath.Join(a.opts.DataDir, "backups")
	if s.BackupDir != "" {
		dir = s.BackupDir
	}
	now := a.opts.Now().In(a.opts.Location)
	res, err := backup.AutoCreate(ctx, a.db, dir, now, s.AutoBackupKeep)
	out := AutoBackupResult{Path: res.Path, Skipped: res.Skipped, Removed: len(res.Removed)}
	if res.Path != "" && !res.Skipped {
		out.Created = true
		_ = a.audit(ctx, a.db, 0, "backup.auto_created", "backup", 0, filepath.Base(res.Path))
		a.log.Info("automatic backup created", "file", res.Path, "removedOld", len(res.Removed))
	}
	if err != nil {
		a.log.Error("automatic backup failed", "error", err.Error(), "file", res.Path)
		return out, err
	}
	if res.Skipped {
		a.log.Info("automatic backup skipped: today's automatic backup already exists", "file", res.Path)
	}
	return out, nil
}

// CreateBackup makes a verified snapshot of the database.
func (a *App) CreateBackup(ctx context.Context, token string) (string, error) {
	actor, err := a.authorize(ctx, token, domain.PermBackupManage)
	if err != nil {
		return "", err
	}
	dir, err := a.BackupDir(ctx)
	if err != nil {
		return "", err
	}
	path, err := backup.Create(ctx, a.db, dir, a.opts.Now())
	if err != nil {
		a.log.Error("backup failed", "error", err.Error())
		return "", err
	}
	_ = a.audit(ctx, a.db, actor.ID, "backup.created", "backup", 0, filepath.Base(path))
	a.log.Info("backup created", "file", path)
	return path, nil
}

// ListBackups lists the available backup files, newest first.
func (a *App) ListBackups(ctx context.Context, token string) ([]string, error) {
	if _, err := a.authorize(ctx, token, domain.PermBackupManage); err != nil {
		return nil, err
	}
	dir, err := a.BackupDir(ctx)
	if err != nil {
		return nil, err
	}
	return backup.List(dir)
}

// ScheduleRestore verifies a backup and arranges for it to be restored the
// next time the application starts (an open database file cannot be replaced
// safely while the program is using it).
func (a *App) ScheduleRestore(ctx context.Context, token, backupPath string) error {
	actor, err := a.authorize(ctx, token, domain.PermBackupManage)
	if err != nil {
		return err
	}
	if err := backup.SchedulePending(ctx, a.opts.DataDir, backupPath); err != nil {
		return err
	}
	_ = a.audit(ctx, a.db, actor.ID, "backup.restore_scheduled", "backup", 0, filepath.Base(backupPath))
	return nil
}
