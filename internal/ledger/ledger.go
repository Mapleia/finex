// Package ledger is the only package that talks to SQLite. It opens and
// migrates the database and stores accounts, categories, rules, settings,
// ingested files, statements, transactions, export batches, transfer pairs,
// the rows generated for mirrored wallets, the files screen's list,
// the statement folder's state and backfill marks.
package ledger

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// Ledger is an open ledger database, or one transaction in it (see Atomic).
type Ledger struct {
	db *sql.DB
	tx *sql.Tx // set on the Ledger Atomic hands out; db is nil there
}

// q is where a query runs: Atomic's transaction, or the database.
func (l *Ledger) q() querier {
	if l.tx != nil {
		return l.tx
	}
	return l.db
}

// IsStorageError reports whether err is the database failing (a full disk, a
// lock, a missing table), not it refusing the data: constraint errors and the
// ledger's own plain errors are refusals.
func IsStorageError(err error) bool {
	var e *sqlite.Error
	if errors.As(err, &e) {
		return e.Code()&0xff != sqlite3.SQLITE_CONSTRAINT
	}
	return errors.Is(err, sql.ErrConnDone) || errors.Is(err, sql.ErrTxDone)
}

// Atomic runs fn with a Ledger whose every operation joins one SQL
// transaction, and commits it when fn returns nil. Otherwise nothing fn did
// is stored. fn must use only the Ledger it is given: the database has one
// connection and the transaction holds it, so any call on l (the outer
// Ledger) inside fn waits for that connection forever. Backups can't run
// inside.
func (l *Ledger) Atomic(fn func(*Ledger) error) error {
	t, err := l.begin()
	if err != nil {
		return err
	}
	defer t.Rollback()
	if err := fn(&Ledger{tx: t.Tx}); err != nil {
		return err
	}
	return t.Commit()
}

// txn is one operation's writes: its own transaction, or inside Atomic a
// savepoint, so a refused operation there undoes only its own writes.
type txn struct {
	*sql.Tx
	savepoint, done bool
}

// begin starts one operation's writes.
func (l *Ledger) begin() (*txn, error) {
	if l.tx == nil {
		tx, err := l.db.Begin()
		if err != nil {
			return nil, err
		}
		return &txn{Tx: tx}, nil
	}
	if _, err := l.tx.Exec("SAVEPOINT op"); err != nil {
		return nil, err
	}
	return &txn{Tx: l.tx, savepoint: true}, nil
}

// Commit commits the transaction or releases the savepoint.
func (t *txn) Commit() error {
	if !t.savepoint {
		return t.Tx.Commit()
	}
	if t.done {
		return sql.ErrTxDone
	}
	t.done = true
	_, err := t.Exec("RELEASE op")
	return err
}

// Rollback undoes the transaction or the savepoint's writes. After Commit it
// does nothing, so it can be deferred.
func (t *txn) Rollback() error {
	if !t.savepoint {
		return t.Tx.Rollback()
	}
	if t.done {
		return sql.ErrTxDone
	}
	t.done = true
	if _, err := t.Exec("ROLLBACK TO op"); err != nil {
		return err
	}
	_, err := t.Exec("RELEASE op")
	return err
}

// migrations run in order; PRAGMA user_version records how many have run.
// Never edit one that has shipped: append a new one. Each spells out its SQL
// rather than using shared constants, so a later change can't alter it.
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
	func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			CREATE TABLE files (
				sha         TEXT PRIMARY KEY,
				name        TEXT NOT NULL,
				parser_id   TEXT NOT NULL,
				ingested_at TEXT NOT NULL -- RFC 3339, UTC
			);
			CREATE TABLE statements (
				id          INTEGER PRIMARY KEY,
				file_sha    TEXT NOT NULL REFERENCES files(sha),
				account_id  TEXT NOT NULL REFERENCES accounts(id),
				id_method   TEXT NOT NULL, -- content | filename | manual
				from_date   TEXT NOT NULL, -- YYYY-MM-DD
				to_date     TEXT NOT NULL,
				opening     INTEGER,       -- minor units; NULL when not printed
				closing     INTEGER,
				problems    TEXT NOT NULL, -- JSON array of sentences
				accept_note TEXT NOT NULL
			);
			CREATE TABLE batches (
				id           INTEGER PRIMARY KEY,
				account_id   TEXT NOT NULL REFERENCES accounts(id),
				opening      INTEGER,      -- the wallet's starting amount on its first batch, NULL when zero or a later batch
				confirmed_at TEXT NOT NULL -- RFC 3339, UTC
			);
			CREATE TABLE txns (
				id               INTEGER PRIMARY KEY,
				statement_id     INTEGER NOT NULL REFERENCES statements(id),
				account_id       TEXT NOT NULL REFERENCES accounts(id),
				position         INTEGER NOT NULL,
				date             TEXT NOT NULL, -- YYYY-MM-DD
				posted           TEXT NOT NULL, -- YYYY-MM-DD, or empty
				amount           INTEGER NOT NULL,
				description      TEXT NOT NULL,
				source_id        TEXT NOT NULL, -- empty when the format has no id
				foreign_amount   INTEGER NOT NULL,
				foreign_currency TEXT NOT NULL,
				rate             TEXT NOT NULL,
				category         TEXT NOT NULL,
				labels           TEXT NOT NULL, -- JSON array
				batch_id         INTEGER REFERENCES batches(id) -- NULL = not exported
			);
			CREATE UNIQUE INDEX txn_source ON txns(account_id, source_id) WHERE source_id <> '';
			CREATE UNIQUE INDEX txn_pos ON txns(statement_id, position);`)
		return err
	},
	func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			CREATE TABLE rules (
				id       INTEGER PRIMARY KEY,
				mode     TEXT NOT NULL CHECK (mode IN ('contains', 'exact')),
				pattern  TEXT NOT NULL CHECK (pattern <> ''),
				category TEXT NOT NULL,
				labels   TEXT NOT NULL -- JSON array
			);
			CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);`)
		return err
	},
	func(tx *sql.Tx) error {
		// The From of the statement whose Opening the account's first export
		// used, on that account's first batch; '' on later batches.
		_, err := tx.Exec(`ALTER TABLE batches ADD COLUMN anchor TEXT NOT NULL DEFAULT ''`)
		return err
	},
	func(tx *sql.Tx) error {
		// Transfers: pairs of rows, the rules that remember a destination, and
		// the mirrors the user undid (their generated row is gone, so the
		// refusal can't live in pairs). It creates tables and their indexes
		// only, so existing rows are untouched.
		_, err := tx.Exec(`
			CREATE TABLE pairs (
				id      INTEGER PRIMARY KEY,
				out_id  INTEGER NOT NULL REFERENCES txns(id),
				in_id   INTEGER NOT NULL REFERENCES txns(id),
				how     TEXT NOT NULL CHECK (how IN ('id', 'amount', 'user', 'mirror')),
				refused INTEGER NOT NULL DEFAULT 0 CHECK (refused IN (0, 1)),
				made_at TEXT NOT NULL, -- RFC 3339, UTC
				CHECK (out_id <> in_id),
				UNIQUE (out_id, in_id)
			);
			CREATE UNIQUE INDEX pair_out ON pairs(out_id) WHERE refused = 0;
			CREATE UNIQUE INDEX pair_in  ON pairs(in_id)  WHERE refused = 0;
			CREATE TABLE pair_rules (
				id               INTEGER PRIMARY KEY,
				account_id       TEXT NOT NULL REFERENCES accounts(id),
				mode             TEXT NOT NULL CHECK (mode IN ('contains', 'exact')),
				pattern          TEXT NOT NULL CHECK (pattern <> ''),
				other_account_id TEXT NOT NULL REFERENCES accounts(id),
				CHECK (account_id <> other_account_id)
			);
			CREATE UNIQUE INDEX pair_rule_once ON pair_rules(account_id, mode, pattern, other_account_id);
			CREATE TABLE mirror_refusals (
				txn_id     INTEGER NOT NULL REFERENCES txns(id),
				account_id TEXT NOT NULL REFERENCES accounts(id),
				PRIMARY KEY (txn_id, account_id)
			);`)
		return err
	},
	func(tx *sql.Tx) error {
		// held marks a row in a saved export the user hasn't confirmed yet;
		// see Hold. Open clears it.
		_, err := tx.Exec(`ALTER TABLE txns ADD COLUMN held INTEGER NOT NULL DEFAULT 0 CHECK (held IN (0, 1))`)
		return err
	},
	func(tx *sql.Tx) error {
		// The files screen's list, so it survives a restart: where each
		// file was read from and the user's edits, never its contents.
		_, err := tx.Exec(`
			CREATE TABLE pending_files (
				position INTEGER PRIMARY KEY, -- list order
				id       TEXT NOT NULL UNIQUE CHECK (id <> ''),
				path     TEXT NOT NULL CHECK (path <> ''),
				entry    TEXT NOT NULL, -- name inside the zip at path; '' for a plain file
				edits    TEXT NOT NULL  -- JSON array of PendingEdit
			);`)
		return err
	},
	func(tx *sql.Tx) error {
		// rule_id: the rule that set the row's category, so pairing may take
		// the row over; NULL when set by hand or by pairing, or uncategorized.
		// rules is rebuilt with AUTOINCREMENT, keeping its ids, so a deleted
		// rule's id never names a new rule.
		if _, err := tx.Exec(`
			CREATE TABLE rules_new (
				id       INTEGER PRIMARY KEY AUTOINCREMENT,
				mode     TEXT NOT NULL CHECK (mode IN ('contains', 'exact')),
				pattern  TEXT NOT NULL CHECK (pattern <> ''),
				category TEXT NOT NULL,
				labels   TEXT NOT NULL -- JSON array
			);
			INSERT INTO rules_new SELECT id, mode, pattern, category, labels FROM rules;
			DROP TABLE rules;
			ALTER TABLE rules_new RENAME TO rules;
			ALTER TABLE txns ADD COLUMN rule_id INTEGER CHECK (rule_id IS NULL OR (rule_id > 0 AND category <> ''));`); err != nil {
			return err
		}
		return backfillRuleIDs(tx)
	},
	func(tx *sql.Tx) error {
		// Transfer belongs to pairing. A Transfer rule keeps only its labels,
		// or goes when it has none, and the open rows such a rule set go back
		// to the rules and pairing, so none stays Transfer out of their reach.
		_, err := tx.Exec(`
			UPDATE txns SET category = '', rule_id = NULL
				WHERE category = 'Transfer' AND rule_id IS NOT NULL AND batch_id IS NULL AND held = 0
				AND NOT EXISTS (SELECT 1 FROM pairs p WHERE p.refused = 0 AND txns.id IN (p.out_id, p.in_id));
			UPDATE rules SET category = '' WHERE category = 'Transfer' AND labels <> '[]';
			DELETE FROM rules WHERE category = 'Transfer';`)
		return err
	},
	func(tx *sql.Tx) error {
		// A rule may also bound the row's amount: hundredths of the currency
		// unit, compared with the amount's size; NULL is no bound.
		_, err := tx.Exec(`
			ALTER TABLE rules ADD COLUMN min_amount INTEGER CHECK (min_amount >= 0);
			ALTER TABLE rules ADD COLUMN max_amount INTEGER CHECK (max_amount >= 0);`)
		return err
	},
	func(tx *sql.Tx) error {
		// The user's backfill decisions; see BackfillMark. Dates are
		// YYYY-MM-DD, or '' where the kind has none.
		_, err := tx.Exec(`
			CREATE TABLE backfill_marks (
				account_id   TEXT NOT NULL,
				kind         TEXT NOT NULL CHECK (kind IN ('first','no-older','unavailable')),
				statement_id INTEGER NOT NULL DEFAULT 0,
				from_date    TEXT NOT NULL DEFAULT '',
				to_date      TEXT NOT NULL DEFAULT '',
				UNIQUE (account_id, kind, statement_id, from_date, to_date)
			);`)
		return err
	},
	func(tx *sql.Tx) error {
		// Rule suggestions the user hid; see Dismissal.
		_, err := tx.Exec(`
			CREATE TABLE dismissed_suggestions (
				pattern  TEXT NOT NULL CHECK (pattern <> ''),
				category TEXT NOT NULL CHECK (category <> ''),
				PRIMARY KEY (pattern, category)
			);`)
		return err
	},
	func(tx *sql.Tx) error {
		// Where each file was read from ('' when unknown) and whether it was
		// committed without a click, and the statement folder's state: every
		// file picked up from it, and the names in it when it was chosen.
		_, err := tx.Exec(`
			ALTER TABLE files ADD COLUMN path TEXT NOT NULL DEFAULT '';
			ALTER TABLE files ADD COLUMN entry TEXT NOT NULL DEFAULT '';
			ALTER TABLE files ADD COLUMN auto INTEGER NOT NULL DEFAULT 0;
			ALTER TABLE pending_files ADD COLUMN folder INTEGER NOT NULL DEFAULT 0;
			CREATE TABLE folder_files (
				sha        TEXT PRIMARY KEY CHECK (sha <> ''),
				name       TEXT NOT NULL,
				recognised INTEGER NOT NULL
			);
			CREATE TABLE folder_present (name TEXT PRIMARY KEY CHECK (name <> ''));`)
		return err
	},
}

// backfillRuleIDs gives each unexported categorized row the id of the one
// category rule matching its description, when the row has that rule's
// category and labels. A row two category rules match, or none, stays manual,
// as does a row whose category left the list (the rule could no longer set
// it) and a side of a live pair (pairing set its Transfer).
// It runs in Go so matching is MatchMode.Matches, not SQL's ASCII-only lower().
func backfillRuleIDs(tx *sql.Tx) error {
	rules, err := queryAll(tx, `SELECT id, mode, pattern, category, labels FROM rules WHERE category <> '' ORDER BY id`,
		func(s scanner) (Rule, error) { return scanRule(s, false) })
	if err != nil {
		return err
	}
	type row struct {
		id             int64
		desc, category string
		labels         []string
	}
	rows, err := queryAll(tx, `SELECT id, description, category, labels FROM txns
		WHERE category IN (SELECT name FROM categories) AND batch_id IS NULL
		AND NOT EXISTS (SELECT 1 FROM pairs p WHERE p.refused = 0 AND txns.id IN (p.out_id, p.in_id))`,
		func(s scanner) (r row, err error) {
			var labels string
			if err = s.Scan(&r.id, &r.desc, &r.category, &labels); err != nil {
				return r, err
			}
			r.labels, err = parseList(labels)
			return r, err
		})
	if err != nil {
		return err
	}
	for _, r := range rows {
		var match []Rule
		for _, rule := range rules {
			if rule.Mode.Matches(rule.Pattern, r.desc) {
				match = append(match, rule)
			}
		}
		missing := func(l string) bool { return !HasLabel(r.labels, l) }
		if len(match) != 1 || match[0].Category != r.category || slices.ContainsFunc(match[0].Labels, missing) {
			continue
		}
		if _, err := tx.Exec(`UPDATE txns SET rule_id=? WHERE id=?`, match[0].ID, r.id); err != nil {
			return err
		}
	}
	return nil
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
	// A saved export lives only as long as the app; see Hold.
	if _, err := db.Exec(`UPDATE txns SET held=0 WHERE held=1`); err != nil {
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
