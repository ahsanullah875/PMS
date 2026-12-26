// Package application contains the use cases of the pharmacy POS: create a
// medicine, receive a purchase, complete a sale, process a return...
//
// Every public method takes a session token and checks the caller's
// permission itself. Hiding a button in the UI is never the only protection.
package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

// Options configures an App.
type Options struct {
	Now        func() time.Time // injectable clock (tests use a fixed time)
	Location   *time.Location   // the pharmacy's time zone; defaults to the computer's
	Logger     *slog.Logger
	DataDir    string // where the database, backups and logs live
	DBPath     string
	BcryptCost int  // 0 = bcrypt default; tests use bcrypt.MinCost for speed
	Demo       bool // true only when started with --demo; gates SeedDemoData
}

// App wires the use cases to the database.
type App struct {
	db   *sql.DB
	opts Options
	log  *slog.Logger

	mu       sync.Mutex
	sessions map[string]*session
	failures map[string]*loginFailures

	// failAt lets tests simulate a database failure at a named step inside a
	// transaction to prove that everything rolls back. It is nil in production.
	failAt func(step string) error
}

// New creates the application services.
func New(db *sql.DB, opts Options) *App {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Location == nil {
		opts.Location = time.Local
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.NewTextHandler(discard{}, nil))
	}
	if opts.BcryptCost == 0 {
		opts.BcryptCost = bcrypt.DefaultCost
	}
	return &App{db: db, opts: opts, log: opts.Logger,
		sessions: map[string]*session{}, failures: map[string]*loginFailures{}}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

// DB exposes the connection for infrastructure tasks such as backups.
func (a *App) DB() *sql.DB { return a.db }

// DataDir is the application data folder.
func (a *App) DataDir() string { return a.opts.DataDir }

// now is the current instant in UTC.
func (a *App) now() time.Time { return a.opts.Now().UTC() }

// today is the pharmacy's current calendar date (midnight UTC marker), so
// expiry checks use the local date, not the UTC date.
func (a *App) today() time.Time { return domain.Date(a.opts.Now().In(a.opts.Location)) }

// DayRange converts a local calendar date range into UTC instants
// [start, end) covering the whole of both days.
func (a *App) DayRange(from, to time.Time) (time.Time, time.Time) {
	loc := a.opts.Location
	start := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, loc)
	end := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
	return start.UTC(), end.UTC()
}

// Today is exported for the UI (default date fields).
func (a *App) Today() time.Time { return a.today() }

// Location returns the pharmacy's configured time zone.
func (a *App) Location() *time.Location { return a.opts.Location }

// hook runs the failure-injection function if a test installed one.
func (a *App) hook(step string) error {
	if a.failAt != nil {
		return a.failAt(step)
	}
	return nil
}

// ---- audit -----------------------------------------------------------------

func (a *App) audit(ctx context.Context, q repository.DBTX, userID int64, action, entityType string, entityID int64, details string) error {
	return repository.InsertAudit(ctx, q, userID, action, entityType, entityID, details, a.now())
}

// ---- authorization ---------------------------------------------------------

// authorize validates the session token, reloads the user from the database
// (so a deactivated or demoted user loses access immediately) and checks the
// permission. An empty permission means "any logged-in user".
func (a *App) authorize(ctx context.Context, token string, perm domain.Permission) (domain.User, error) {
	uid, err := a.touchSession(ctx, token)
	if err != nil {
		return domain.User{}, err
	}
	u, err := repository.GetUser(ctx, a.db, uid)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			a.Logout(token)
			return domain.User{}, domain.ErrUnauthenticated
		}
		return domain.User{}, err
	}
	if !u.Active {
		a.Logout(token)
		return domain.User{}, domain.ErrUnauthenticated
	}
	if perm != "" && !u.Role.Can(perm) {
		a.log.Warn("permission denied", "user", u.Username, "permission", string(perm))
		return domain.User{}, fmt.Errorf("%w (%s)", domain.ErrForbidden, perm)
	}
	return u, nil
}

// Current returns the logged-in user for a token.
func (a *App) Current(ctx context.Context, token string) (domain.User, error) {
	return a.authorize(ctx, token, "")
}

// Can reports whether the logged-in user holds a permission (for the UI to
// choose which menus to show; the services still enforce permissions).
func (a *App) Can(ctx context.Context, token string, perm domain.Permission) bool {
	u, err := a.authorize(ctx, token, "")
	return err == nil && u.Role.Can(perm)
}

// ---- small helpers ---------------------------------------------------------

func newValidation(format string, args ...any) error {
	return domain.NewValidationError(fmt.Sprintf(format, args...))
}

// friendly turns an error into text suitable for a dialog.
func Friendly(err error) string {
	if err == nil {
		return ""
	}
	var ve *domain.ValidationError
	if errors.As(err, &ve) {
		return strings.Join(ve.Problems, "\n")
	}
	switch {
	case errors.Is(err, domain.ErrForbidden), errors.Is(err, domain.ErrUnauthenticated),
		errors.Is(err, domain.ErrInvalidCredentials), errors.Is(err, domain.ErrInsufficientStock),
		errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrNotFound), errors.Is(err, domain.ErrBatchNotSellable):
		return err.Error()
	}
	return "Something went wrong and the operation was not completed. Details were written to the log."
}
