// Command pharmacy-pos is the Pharmacy POS desktop application.
package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/infrastructure/backup"
	"pharmacy-pos/internal/infrastructure/database"
	"pharmacy-pos/internal/infrastructure/logging"
	"pharmacy-pos/internal/ui"
)

var version = "1.0.0"

//go:embed Icon.png
var iconPNG []byte

func main() {
	dataDirFlag := flag.String("data-dir", "", "folder for the database, backups and logs (default: your user configuration folder)")
	demo := flag.Bool("demo", false, "use a SEPARATE demo database (inside <data-dir>/demo) where sample data can be loaded from Settings")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("pharmacy-pos", version)
		return
	}
	if err := run(*dataDirFlag, *demo); err != nil {
		fmt.Fprintln(os.Stderr, "pharmacy-pos:", err)
		os.Exit(1)
	}
}

// dataDir chooses where the application keeps its files: the --data-dir flag,
// the PHARMACY_POS_DATA_DIR variable, or the operating system's per-user
// configuration folder (never a temporary folder or the current directory).
//
//	Windows: %AppData%\PharmacyPOS      Linux: ~/.config/PharmacyPOS
func dataDir(flagValue string, demo bool) (string, error) {
	dir := flagValue
	if dir == "" {
		dir = os.Getenv("PHARMACY_POS_DATA_DIR")
	}
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("cannot find your user configuration folder (%v); use --data-dir", err)
		}
		dir = filepath.Join(base, "PharmacyPOS")
	}
	if demo {
		dir = filepath.Join(dir, "demo")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(abs, 0o700); err != nil {
		return "", fmt.Errorf("create data folder %s: %w", abs, err)
	}
	return abs, nil
}

func run(dataDirFlag string, demo bool) error {
	dir, err := dataDir(dataDirFlag, demo)
	if err != nil {
		return err
	}
	logger, closeLog, err := logging.Setup(filepath.Join(dir, "logs"))
	if err != nil {
		return err
	}
	defer closeLog()
	logger.Info("starting", "version", version, "dataDir", dir, "demo", demo)

	dbPath := filepath.Join(dir, "pharmacy.db")
	ctx := context.Background()

	// A restore chosen in the previous session is applied BEFORE the database is opened.
	notice := ""
	applied, safety, err := backup.ApplyPending(ctx, dir, dbPath, time.Now())
	switch {
	case err != nil:
		logger.Error("pending restore failed", "error", err.Error())
		notice = "The backup could not be restored: " + err.Error()
	case applied:
		logger.Info("backup restored", "safetyCopy", safety)
		notice = "The backup was restored. A copy of the data it replaced was kept at: " + safety
	}

	db, err := database.Open(dbPath)
	if err != nil {
		logger.Error("cannot open database", "error", err.Error())
		return fmt.Errorf("cannot open the database %s: %w", dbPath, err)
	}
	defer func() {
		// Graceful shutdown: flush the write-ahead log into the main file.
		_, _ = db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		if err := db.Close(); err != nil {
			logger.Error("closing database", "error", err.Error())
		}
		logger.Info("stopped")
	}()

	svc := application.New(db, application.Options{Logger: logger, DataDir: dir, DBPath: dbPath, Demo: demo})
	if res, err := svc.AutoBackup(ctx); err != nil {
		logger.Error("automatic backup on start failed", "error", err.Error())
		if res.Created {
			notice = appendNotice(notice, "An automatic backup was created, but old automatic backups could not be removed: "+err.Error())
		} else {
			notice = appendNotice(notice, "The automatic backup could not be created: "+err.Error())
		}
	}
	a := app.NewWithID("com.pharmacypos.desktop")
	a.SetIcon(fyne.NewStaticResource("Icon.png", iconPNG))
	ui.Run(a, svc, notice, demo)
	// If the program stayed open past midnight, keep the automatic backup for the new day.
	_, _ = svc.AutoBackup(ctx)
	return nil
}

func appendNotice(current, extra string) string {
	if current == "" {
		return extra
	}
	return current + " " + extra
}
