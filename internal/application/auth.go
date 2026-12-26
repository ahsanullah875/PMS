package application

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"pharmacy-pos/internal/domain"
	"pharmacy-pos/internal/infrastructure/repository"
)

type session struct {
	userID    int64
	expiresAt time.Time
}

type loginFailures struct {
	count       int
	lockedUntil time.Time
	lastSeen    time.Time
}

const (
	maxLoginFailures    = 5
	lockoutDuration     = 5 * time.Minute
	maxTrackedLoginKeys = 1024
)

// dummyHash is compared when a username does not exist, so a wrong username
// and a wrong password take about the same time.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), bcrypt.DefaultCost)

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// NeedsSetup is true until the first admin account exists.
func (a *App) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := repository.CountUsers(ctx, a.db)
	return n == 0, err
}

// SetupAdmin creates the very first administrator. It refuses to run once any
// user exists, so it cannot be used later to add an admin behind the back of
// the permission system. There is deliberately no default password.
func (a *App) SetupAdmin(ctx context.Context, username, fullName, password string) (domain.User, error) {
	username, fullName = strings.TrimSpace(username), strings.TrimSpace(fullName)
	if err := domain.ValidateUsername(username); err != nil {
		return domain.User{}, err
	}
	if fullName == "" {
		return domain.User{}, newValidation("full name is required")
	}
	if err := domain.ValidatePassword(password, username); err != nil {
		return domain.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), a.opts.BcryptCost)
	if err != nil {
		return domain.User{}, fmt.Errorf("hash password: %w", err)
	}
	u := domain.User{Username: username, FullName: fullName, PasswordHash: string(hash), Role: domain.RoleAdmin, Active: true}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		n, err := repository.CountUsers(ctx, tx)
		if err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%w: setup has already been completed", domain.ErrConflict)
		}
		if err := repository.InsertUser(ctx, tx, &u, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.ID, "user.setup_admin", "user", u.ID, "first administrator created")
	})
	if err != nil {
		return domain.User{}, err
	}
	a.log.Info("first admin created", "username", username)
	u.PasswordHash = ""
	return u, nil
}

// Session is what the UI keeps after login.
type Session struct {
	Token string
	User  domain.User
}

// Login checks the credentials and starts a session. After 5 wrong passwords
// the account is locked for 5 minutes (slows down password guessing).
func (a *App) Login(ctx context.Context, username, password string) (Session, error) {
	username = strings.TrimSpace(username)
	key := strings.ToLower(username)

	a.mu.Lock()
	f := a.failures[key]
	if f != nil && a.now().Before(f.lockedUntil) {
		a.mu.Unlock()
		return Session{}, fmt.Errorf("%w: too many failed attempts, try again in a few minutes", domain.ErrInvalidCredentials)
	}
	a.mu.Unlock()

	u, err := repository.GetUserByUsername(ctx, a.db, username)
	hash := string(dummyHash)
	if err == nil {
		hash = u.PasswordHash
	} else if !errors.Is(err, domain.ErrNotFound) {
		return Session{}, err
	}
	pwErr := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	if err != nil || pwErr != nil || !u.Active {
		a.recordFailure(key)
		loggedName := username
		if err != nil {
			loggedName = "unknown user" // avoid logging passwords mistyped in the username field
		}
		a.log.Warn("failed login", "username", loggedName)
		_ = a.audit(ctx, a.db, 0, "auth.login_failed", "user", 0, "username: "+loggedName)
		return Session{}, domain.ErrInvalidCredentials
	}
	a.mu.Lock()
	delete(a.failures, key)
	a.mu.Unlock()

	token, err := newToken()
	if err != nil {
		return Session{}, err
	}
	settings, err := repository.LoadSettings(ctx, a.db)
	if err != nil {
		return Session{}, err
	}
	a.mu.Lock()
	a.sessions[token] = &session{userID: u.ID, expiresAt: a.now().Add(time.Duration(settings.SessionTimeoutMinutes) * time.Minute)}
	a.mu.Unlock()
	_ = repository.SetLastLogin(ctx, a.db, u.ID, a.now())
	_ = a.audit(ctx, a.db, u.ID, "auth.login", "user", u.ID, "")
	u.PasswordHash = ""
	return Session{Token: token, User: u}, nil
}

func (a *App) recordFailure(key string) {
	now := a.now()
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.failures) >= maxTrackedLoginKeys {
		for k, v := range a.failures {
			if !now.Before(v.lockedUntil) && now.Sub(v.lastSeen) > lockoutDuration {
				delete(a.failures, k)
			}
		}
	}
	f := a.failures[key]
	if f == nil {
		if len(a.failures) >= maxTrackedLoginKeys {
			return
		}
		f = &loginFailures{}
		a.failures[key] = f
	}
	f.lastSeen = now
	f.count++
	if f.count >= maxLoginFailures {
		f.lockedUntil = now.Add(lockoutDuration)
		f.count = 0
	}
}

func (a *App) clearFailures(username string) {
	a.mu.Lock()
	delete(a.failures, strings.ToLower(strings.TrimSpace(username)))
	a.mu.Unlock()
}

func (a *App) revokeUserSessions(userID int64, keepToken string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for tok, s := range a.sessions {
		if s.userID == userID && tok != keepToken {
			delete(a.sessions, tok)
		}
	}
}

// Logout ends a session.
func (a *App) Logout(token string) {
	a.mu.Lock()
	delete(a.sessions, token)
	a.mu.Unlock()
}

// touchSession validates a token and extends its idle timeout without holding
// the session mutex during database I/O.
func (a *App) touchSession(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, domain.ErrUnauthenticated
	}
	now := a.now()
	a.mu.Lock()
	s, ok := a.sessions[token]
	if !ok {
		a.mu.Unlock()
		return 0, domain.ErrUnauthenticated
	}
	if !now.Before(s.expiresAt) {
		delete(a.sessions, token)
		a.mu.Unlock()
		return 0, fmt.Errorf("%w (your session timed out)", domain.ErrUnauthenticated)
	}
	uid := s.userID
	a.mu.Unlock()

	// Sliding expiry: read timeout outside the mutex so DB latency doesn't block all auth checks.
	timeout := 30 * time.Minute
	if st, err := repository.LoadSettings(ctx, a.db); err == nil {
		timeout = time.Duration(st.SessionTimeoutMinutes) * time.Minute
	}
	a.mu.Lock()
	if cur, stillOk := a.sessions[token]; stillOk && now.Before(cur.expiresAt) {
		cur.expiresAt = now.Add(timeout)
	}
	a.mu.Unlock()
	return uid, nil
}

// ChangeOwnPassword lets any logged-in user change their password.
func (a *App) ChangeOwnPassword(ctx context.Context, token, oldPassword, newPassword string) error {
	u, err := a.authorize(ctx, token, "")
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)) != nil {
		return domain.ErrInvalidCredentials
	}
	if err := domain.ValidatePassword(newPassword, u.Username); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), a.opts.BcryptCost)
	if err != nil {
		return err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.UpdatePasswordHash(ctx, tx, u.ID, string(hash), a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, u.ID, "user.password_changed", "user", u.ID, "")
	})
	if err == nil {
		a.revokeUserSessions(u.ID, token)
	}
	return err
}

// ---- user management (admin) -----------------------------------------------

// ListUsers returns all users without password hashes.
func (a *App) ListUsers(ctx context.Context, token string) ([]domain.User, error) {
	if _, err := a.authorize(ctx, token, domain.PermUsersManage); err != nil {
		return nil, err
	}
	users, err := repository.ListUsers(ctx, a.db)
	for i := range users {
		users[i].PasswordHash = ""
	}
	return users, err
}

// CreateUser adds a cashier or another admin.
func (a *App) CreateUser(ctx context.Context, token, username, fullName, password string, role domain.Role) (domain.User, error) {
	actor, err := a.authorize(ctx, token, domain.PermUsersManage)
	if err != nil {
		return domain.User{}, err
	}
	username, fullName = strings.TrimSpace(username), strings.TrimSpace(fullName)
	if err := domain.ValidateUsername(username); err != nil {
		return domain.User{}, err
	}
	if fullName == "" {
		return domain.User{}, newValidation("full name is required")
	}
	if !role.Valid() {
		return domain.User{}, newValidation("choose a valid role")
	}
	if err := domain.ValidatePassword(password, username); err != nil {
		return domain.User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), a.opts.BcryptCost)
	if err != nil {
		return domain.User{}, err
	}
	u := domain.User{Username: username, FullName: fullName, PasswordHash: string(hash), Role: role, Active: true}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.InsertUser(ctx, tx, &u, a.now()); err != nil {
			if errors.Is(err, domain.ErrConflict) {
				return newValidation("the username %q is already taken", username)
			}
			return err
		}
		return a.audit(ctx, tx, actor.ID, "user.created", "user", u.ID, fmt.Sprintf("username=%s role=%s", username, role))
	})
	u.PasswordHash = ""
	return u, err
}

// UpdateUser changes a user's name, role or active flag. It refuses changes
// that would lock everyone out: you cannot deactivate or demote yourself, and
// the last active admin must stay an admin.
func (a *App) UpdateUser(ctx context.Context, token string, id int64, fullName string, role domain.Role, active bool) error {
	actor, err := a.authorize(ctx, token, domain.PermUsersManage)
	if err != nil {
		return err
	}
	fullName = strings.TrimSpace(fullName)
	if fullName == "" {
		return newValidation("full name is required")
	}
	if !role.Valid() {
		return newValidation("choose a valid role")
	}
	return repository.WithTx(ctx, a.db, func(tx repoTx) error {
		target, err := repository.GetUser(ctx, tx, id)
		if err != nil {
			return err
		}
		if target.ID == actor.ID && (role != target.Role || !active) {
			return newValidation("you cannot change your own role or deactivate your own account")
		}
		if target.Role == domain.RoleAdmin && target.Active && (role != domain.RoleAdmin || !active) {
			n, err := repository.CountActiveAdmins(ctx, tx)
			if err != nil {
				return err
			}
			if n <= 1 {
				return newValidation("at least one active administrator must remain")
			}
		}
		target.FullName, target.Role, target.Active = fullName, role, active
		if err := repository.UpdateUser(ctx, tx, target, a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "user.updated", "user", id, fmt.Sprintf("role=%s active=%t", role, active))
	})
}

// ResetPassword lets an admin set a new password for another user.
func (a *App) ResetPassword(ctx context.Context, token string, id int64, newPassword string) error {
	actor, err := a.authorize(ctx, token, domain.PermUsersManage)
	if err != nil {
		return err
	}
	target, err := repository.GetUser(ctx, a.db, id)
	if err != nil {
		return err
	}
	if err := domain.ValidatePassword(newPassword, target.Username); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), a.opts.BcryptCost)
	if err != nil {
		return err
	}
	err = repository.WithTx(ctx, a.db, func(tx repoTx) error {
		if err := repository.UpdatePasswordHash(ctx, tx, id, string(hash), a.now()); err != nil {
			return err
		}
		return a.audit(ctx, tx, actor.ID, "user.password_reset", "user", id, "")
	})
	if err == nil {
		a.revokeUserSessions(id, "")
		a.clearFailures(target.Username)
	}
	return err
}
