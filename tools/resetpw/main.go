// Command resetpw is an offline administrator tool to reset a Pharmacy POS
// user password directly in the SQLite database. Run it only with physical
// access while the main application is closed.
package main

import (
	"database/sql"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/bcrypt"
)

func defaultDBPath() string {
	base, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "PharmacyPOS", "pharmacy.db")
}

func main() {
	dbFlag := flag.String("db", "", "path to the sqlite database (default: OS PharmacyPOS config folder)")
	list := flag.Bool("list", false, "list users")
	username := flag.String("username", "", "username to reset")
	password := flag.String("password", "", "new password")
	cost := flag.Int("cost", bcrypt.DefaultCost, "bcrypt cost")
	flag.Parse()

	dbPath := strings.TrimSpace(*dbFlag)
	if dbPath == "" {
		dbPath = defaultDBPath()
	}
	if dbPath == "" {
		fatal("could not determine database path; pass -db <path>")
	}
	if _, err := os.Stat(dbPath); err != nil {
		fatal("database not found at %s: %v", dbPath, err)
	}

	db, err := sql.Open("sqlite3", dbPath+"?_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		fatal("open db: %v", err)
	}
	defer db.Close()

	if *list {
		rows, err := db.Query(`SELECT id, username, full_name, COALESCE(NULLIF(job_role, ''), role), active, last_login_at FROM users ORDER BY username`)
		if err != nil {
			fatal("query: %v", err)
		}
		defer rows.Close()
		fmt.Println("id | username | full_name | role | active | last_login_at")
		for rows.Next() {
			var id int
			var u, full, role, last sql.NullString
			var active int
			if err := rows.Scan(&id, &u, &full, &role, &active, &last); err != nil {
				fatal("scan: %v", err)
			}
			lastS := ""
			if last.Valid {
				lastS = last.String
			}
			fmt.Printf("%d | %s | %s | %s | %d | %s\n", id, u.String, full.String, role.String, active, lastS)
		}
		if err := rows.Err(); err != nil {
			fatal("rows: %v", err)
		}
		return
	}

	if *username == "" || *password == "" {
		fmt.Fprintln(os.Stderr, "usage: resetpw -db <path> -username <user> -password <pw>   (or -list)")
		os.Exit(2)
	}
	if *cost < bcrypt.MinCost || *cost > bcrypt.MaxCost {
		fatal("bcrypt cost must be between %d and %d", bcrypt.MinCost, bcrypt.MaxCost)
	}
	if len(*password) < 8 || len(*password) > 72 {
		fatal("password must be between 8 and 72 characters")
	}
	hasLetter, hasDigit := false, false
	for _, r := range *password {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			hasLetter = true
		}
		if r >= '0' && r <= '9' {
			hasDigit = true
		}
	}
	if !hasLetter || !hasDigit {
		fatal("password must contain at least one letter and one digit")
	}
	if strings.EqualFold(*password, *username) {
		fatal("password must not be the same as the username")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(*password), *cost)
	if err != nil {
		fatal("hash: %v", err)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	tx, err := db.Begin()
	if err != nil {
		fatal("begin tx: %v", err)
	}
	defer tx.Rollback()

	var userID int64
	if err := tx.QueryRow(`SELECT id FROM users WHERE username = ? COLLATE NOCASE`, *username).Scan(&userID); err != nil {
		if err == sql.ErrNoRows {
			fatal("no user with username %q found", *username)
		}
		fatal("lookup user: %v", err)
	}
	if _, err := tx.Exec(`UPDATE users SET password_hash = ?, updated_at = ? WHERE id = ?`, string(hash), now, userID); err != nil {
		fatal("update: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO audit_logs (created_at, user_id, action, entity_type, entity_id, details) VALUES (?, NULL, 'user.password_reset_cli', 'user', ?, ?)`,
		now, userID, "offline password reset via resetpw for "+*username); err != nil {
		fatal("audit: %v", err)
	}
	if err := tx.Commit(); err != nil {
		fatal("commit: %v", err)
	}
	fmt.Printf("password reset OK for user %q\n", *username)
}

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "resetpw: "+format+"\n", args...)
	os.Exit(1)
}
