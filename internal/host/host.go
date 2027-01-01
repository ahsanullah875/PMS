// Package host manages the application lifecycle and data directory.
package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"pharmacy-pos/internal/application"
	"pharmacy-pos/internal/infrastructure/database"
)

// ErrAlreadyRunning is returned when another instance of the application is already running.
var ErrAlreadyRunning = fmt.Errorf("another instance is already running")

// Config holds configuration for the host.
type Config struct {
	DataDir string
	Demo    bool
	Version string
}

// App represents the application host.
type App struct {
	App *application.App
	// Lock file handle to keep the lock held for the life of the app
	lockFile *dataLock
}

// Close closes the database connection and releases any resources.
func (a *App) Close(ctx context.Context) error {
	// Clean up database connections
	a.App.DB().Close()
	if a.lockFile != nil {
		return a.lockFile.Close()
	}
	return nil
}

// Open initializes the application host.
func Open(ctx context.Context, config Config) (*App, chan string, error) {
	// Create data directory if it doesn't exist
	if err := os.MkdirAll(config.DataDir, 0755); err != nil {
		return nil, nil, fmt.Errorf("create data directory: %w", err)
	}

	// Check for existing lock file and try to acquire a lock on it
	fileLock, err := acquireDataLock(config.DataDir)
	if err != nil {
		return nil, nil, err
	}

	// Open database
	db, err := database.Open(filepath.Join(config.DataDir, "pharmacy.db"))
	if err != nil {
		fileLock.Close()
		return nil, nil, fmt.Errorf("open database: %w", err)
	}

	// Initialize application
	opts := application.Options{
		DataDir: config.DataDir,
		DBPath:  filepath.Join(config.DataDir, "pharmacy.db"),
		Demo:    config.Demo,
	}
	app := application.New(db, opts)
	if err != nil {
		fileLock.Close()
		return nil, nil, fmt.Errorf("create application: %w", err)
	}

	// Create notification channel for UI updates
	notice := make(chan string, 10)

	return &App{App: app, lockFile: fileLock}, notice, nil
}

// Close shuts down the application host.
func Close(ctx context.Context, a *App, dataDir string) error {
	// Clean up database connections
	a.App.DB().Close()

	// Release lock file
	if a.lockFile != nil {
		a.lockFile.Close()
	}

	return nil
}

// ResolveDataDir resolves the data directory path.
func ResolveDataDir(flag string, demo bool) (string, error) {
	if flag != "" {
		abs, err := filepath.Abs(flag)
		if err != nil {
			return "", err
		}
		if demo {
			abs = filepath.Join(abs, "demo")
		}
		return abs, nil
	}

	if env := os.Getenv("PHARMACY_POS_DATA_DIR"); env != "" {
		abs, err := filepath.Abs(env)
		if err != nil {
			return "", err
		}
		if demo {
			abs = filepath.Join(abs, "demo")
		}
		return abs, nil
	}

	// Default to user configuration directory
	var dir string
	switch runtime.GOOS {
	case "windows":
		dir = os.Getenv("APPDATA")
		if dir == "" {
			dir = filepath.Join(os.Getenv("USERPROFILE"), "AppData", "Roaming")
		}
		dir = filepath.Join(dir, "PharmacyPOS")
	case "darwin": // macOS
		dir = filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "PharmacyPOS")
	default: // linux and others
		base, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("cannot find your user configuration folder (%v); use --data-dir", err)
		}
		dir = filepath.Join(base, "PharmacyPOS")
	}

	if demo {
		dir = filepath.Join(dir, "demo")
	}

	return dir, nil
}
