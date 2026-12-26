package repository

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"pharmacy-pos/internal/domain"
)

const userCols = `id, username, full_name, password_hash, role, job_role, active, created_at, updated_at, last_login_at`

func scanUser(r interface{ Scan(...any) error }) (domain.User, error) {
	var u domain.User
	var role, jobRole, created, updated string
	var active int
	var last sql.NullString
	if err := r.Scan(&u.ID, &u.Username, &u.FullName, &u.PasswordHash, &role, &jobRole, &active, &created, &updated, &last); err != nil {
		return u, err
	}
	if jobRole != "" {
		role = jobRole
	}
	u.Role = domain.Role(role)
	u.Active = active == 1
	u.CreatedAt, u.UpdatedAt, u.LastLoginAt = parseTS(created), parseTS(updated), parseNullTS(last)
	return u, nil
}

// legacyRole keeps users.role inside the old CHECK constraint while job_role
// carries the real role (including pharmacist).
func legacyRole(role domain.Role) string {
	if role == domain.RoleAdmin {
		return string(domain.RoleAdmin)
	}
	return string(domain.RoleCashier)
}

func InsertUser(ctx context.Context, q DBTX, u *domain.User, now time.Time) error {
	res, err := q.ExecContext(ctx, `INSERT INTO users (username, full_name, password_hash, role, job_role, active, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, u.Username, u.FullName, u.PasswordHash, legacyRole(u.Role), string(u.Role), b2i(u.Active), ts(now), ts(now))
	if err != nil {
		return mapErr(err, "create user")
	}
	u.ID, _ = res.LastInsertId()
	u.CreatedAt, u.UpdatedAt = now, now
	return nil
}

func GetUser(ctx context.Context, q DBTX, id int64) (domain.User, error) {
	u, err := scanUser(q.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	return u, mapErr(err, "user")
}

func GetUserByUsername(ctx context.Context, q DBTX, username string) (domain.User, error) {
	u, err := scanUser(q.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
	return u, mapErr(err, "user")
}

func ListUsers(ctx context.Context, q DBTX) ([]domain.User, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY username`)
	if err != nil {
		return nil, mapErr(err, "list users")
	}
	defer rows.Close()
	var out []domain.User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, mapErr(err, "list users")
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func CountUsers(ctx context.Context, q DBTX) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, mapErr(err, "count users")
}

func CountActiveAdmins(ctx context.Context, q DBTX) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE COALESCE(NULLIF(job_role, ''), role) = 'admin' AND active = 1`).Scan(&n)
	return n, mapErr(err, "count admins")
}

func UpdateUser(ctx context.Context, q DBTX, u domain.User, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE users SET full_name = ?, role = ?, job_role = ?, active = ?, updated_at = ? WHERE id = ?`,
		u.FullName, legacyRole(u.Role), string(u.Role), b2i(u.Active), ts(now), u.ID)
	return affected(res, err, "update user")
}

func UpdatePasswordHash(ctx context.Context, q DBTX, id int64, hash string, now time.Time) error {
	res, err := q.ExecContext(ctx, `UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, hash, ts(now), id)
	return affected(res, err, "update password")
}

func SetLastLogin(ctx context.Context, q DBTX, id int64, now time.Time) error {
	_, err := q.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, ts(now), id)
	return mapErr(err, "record login")
}

// affected turns "0 rows changed" into ErrNotFound.
func affected(res sql.Result, err error, what string) error {
	if err != nil {
		return mapErr(err, what)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return mapErr(sql.ErrNoRows, what)
	}
	return nil
}

// ---- settings --------------------------------------------------------------

func LoadSettings(ctx context.Context, q DBTX) (domain.Settings, error) {
	s := domain.DefaultSettings()
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM settings`)
	if err != nil {
		return s, mapErr(err, "load settings")
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return s, mapErr(err, "load settings")
		}
		n, _ := strconv.ParseInt(v, 10, 64)
		switch k {
		case "pharmacy_name":
			s.PharmacyName = v
		case "address":
			s.Address = v
		case "phone":
			s.Phone = v
		case "currency_symbol":
			s.CurrencySymbol = v
		case "receipt_footer":
			s.ReceiptFooter = v
		case "default_reorder_threshold":
			s.DefaultReorderThreshold = n
		case "near_expiry_days":
			s.NearExpiryDays = int(n)
		case "cashier_max_discount_bp":
			s.CashierMaxDiscountBP = n
		case "tax_enabled":
			s.TaxEnabled = v == "1"
		case "tax_name":
			s.TaxName = v
		case "tax_rate_bp":
			s.TaxRateBP = n
		case "backup_dir":
			s.BackupDir = v
		case "session_timeout_minutes":
			s.SessionTimeoutMinutes = int(n)
		case "auto_backup_enabled":
			s.AutoBackupEnabled = v == "1"
		case "auto_backup_keep":
			s.AutoBackupKeep = int(n)
		}
	}
	return s, rows.Err()
}

func SaveSettings(ctx context.Context, q DBTX, s domain.Settings) error {
	kv := [][2]string{
		{"pharmacy_name", s.PharmacyName}, {"address", s.Address}, {"phone", s.Phone},
		{"currency_symbol", s.CurrencySymbol}, {"receipt_footer", s.ReceiptFooter},
		{"default_reorder_threshold", strconv.FormatInt(s.DefaultReorderThreshold, 10)},
		{"near_expiry_days", strconv.Itoa(s.NearExpiryDays)},
		{"cashier_max_discount_bp", strconv.FormatInt(s.CashierMaxDiscountBP, 10)},
		{"tax_enabled", strconv.Itoa(b2i(s.TaxEnabled))}, {"tax_name", s.TaxName},
		{"tax_rate_bp", strconv.FormatInt(s.TaxRateBP, 10)}, {"backup_dir", s.BackupDir},
		{"session_timeout_minutes", strconv.Itoa(s.SessionTimeoutMinutes)},
		{"auto_backup_enabled", strconv.Itoa(b2i(s.AutoBackupEnabled))},
		{"auto_backup_keep", strconv.Itoa(s.AutoBackupKeep)},
	}
	for _, p := range kv {
		if _, err := q.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, p[0], p[1]); err != nil {
			return mapErr(err, "save settings")
		}
	}
	return nil
}

// ---- audit log -------------------------------------------------------------

func InsertAudit(ctx context.Context, q DBTX, userID int64, action, entityType string, entityID int64, details string, now time.Time) error {
	_, err := q.ExecContext(ctx, `INSERT INTO audit_logs (created_at, user_id, action, entity_type, entity_id, details)
		VALUES (?, ?, ?, ?, ?, ?)`, ts(now), nullID(userID), action, entityType, entityID, details)
	return mapErr(err, "write audit log")
}

type AuditFilter struct {
	From, To time.Time // zero = unbounded
	UserID   int64
	Action   string
	Limit    int
	NoLimit  bool
}

func ListAudit(ctx context.Context, q DBTX, f AuditFilter) ([]domain.AuditLog, error) {
	query := `SELECT a.id, a.created_at, COALESCE(a.user_id, 0), COALESCE(u.username, ''), a.action, a.entity_type, a.entity_id, a.details
		FROM audit_logs a LEFT JOIN users u ON u.id = a.user_id WHERE 1=1`
	var args []any
	if !f.From.IsZero() {
		query += ` AND a.created_at >= ?`
		args = append(args, ts(f.From))
	}
	if !f.To.IsZero() {
		query += ` AND a.created_at < ?`
		args = append(args, ts(f.To))
	}
	if f.UserID > 0 {
		query += ` AND a.user_id = ?`
		args = append(args, f.UserID)
	}
	if f.Action != "" {
		query += ` AND a.action = ?`
		args = append(args, f.Action)
	}
	if !f.NoLimit {
		if f.Limit <= 0 {
			f.Limit = 500
		}
		query += ` ORDER BY a.id DESC LIMIT ?`
		args = append(args, f.Limit)
	} else {
		query += ` ORDER BY a.id DESC`
	}
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, mapErr(err, "list audit log")
	}
	defer rows.Close()
	var out []domain.AuditLog
	for rows.Next() {
		var a domain.AuditLog
		var created string
		if err := rows.Scan(&a.ID, &created, &a.UserID, &a.Username, &a.Action, &a.EntityType, &a.EntityID, &a.Details); err != nil {
			return nil, mapErr(err, "list audit log")
		}
		a.CreatedAt = parseTS(created)
		out = append(out, a)
	}
	return out, rows.Err()
}
