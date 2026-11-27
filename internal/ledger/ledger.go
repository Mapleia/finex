// Package ledger is the only package that talks to SQLite. It owns the
// database file: opening it, migrating its schema, and storing accounts,
// categories and (in later tasks) statements and transactions.
package ledger

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// Ledger is an open ledger database.
type Ledger struct {
	db *sql.DB
}

// migrations run in order; PRAGMA user_version records how many have run.
// Never edit one that has shipped: append a new one.
var migrations = []func(*sql.Tx) error{
	func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			CREATE TABLE accounts (
				id          TEXT PRIMARY KEY,
				institution TEXT NOT NULL,
				kind        TEXT NOT NULL,
				formats     TEXT NOT NULL, -- JSON array of parser IDs
				currency    TEXT NOT NULL,
				wallet      TEXT NOT NULL,
				match       TEXT NOT NULL,
				start       TEXT NOT NULL  -- YYYY-MM-DD, or empty for no start date
			);
			CREATE TABLE categories (
				position INTEGER PRIMARY KEY,
				name     TEXT NOT NULL UNIQUE
			);`)
		return err
	},
}

// Open opens the ledger at path, creating it if needed, and runs any pending
// migrations. It fails if the file was written by a newer version of the app.
func Open(path string) (*Ledger, error) {
	// The pragmas go in the DSN so every pooled connection gets them, not only
	// the first one. The path is escaped so "?" and "#" in it stay part of the name.
	uri := (&url.URL{Path: filepath.ToSlash(path)}).EscapedPath()
	dsn := "file:" + uri + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer at a time
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &Ledger{db: db}, nil
}

// Close closes the database.
func (l *Ledger) Close() error {
	return l.db.Close()
}

// migrate brings db up to date, one transaction per migration.
func migrate(db *sql.DB) error {
	var v int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > len(migrations) {
		return fmt.Errorf("this app is older than the data: ledger schema version %d, app knows %d", v, len(migrations))
	}
	for i := v; i < len(migrations); i++ {
		tx, err := db.Begin()
		if err != nil {
			return err
		}
		if err := migrations[i](tx); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
