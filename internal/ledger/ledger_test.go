package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func userVersion(t *testing.T, l *Ledger) int {
	t.Helper()
	var v int
	if err := l.db.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenMigratesOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finex.db")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := userVersion(t, l); got != len(migrations) {
		t.Fatalf("user_version = %d, want %d", got, len(migrations))
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = Open(path)
	if err != nil {
		t.Fatalf("second Open: %v", err)
	}
	defer l.Close()
	if got := userVersion(t, l); got != len(migrations) {
		t.Fatalf("user_version after reopen = %d, want %d", got, len(migrations))
	}
}

func TestOpenNewerSchemaRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), "finex.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	_, err = Open(path)
	if err == nil || !strings.Contains(err.Error(), "app is older than the data") {
		t.Fatalf("Open error = %v, want one saying the app is older than the data", err)
	}
}

func TestBackup(t *testing.T) {
	dir := t.TempDir()
	l, err := Open(filepath.Join(dir, "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if err := l.AddAccount(stubRegistry(), validAccount()); err != nil {
		t.Fatal(err)
	}

	backups := filepath.Join(dir, "backups")
	start := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	var newest string
	for i := range 22 {
		if newest, err = l.Backup(backups, start.Add(time.Duration(i)*time.Second)); err != nil {
			t.Fatal(err)
		}
	}

	files, _ := filepath.Glob(filepath.Join(backups, "*.db"))
	if len(files) != 20 {
		t.Fatalf("%d backups remain, want 20", len(files))
	}
	for i := range 2 {
		gone := filepath.Join(backups, "finex-"+start.Add(time.Duration(i)*time.Second).Format("20060102-150405")+".db")
		if slices.Contains(files, gone) {
			t.Errorf("oldest backup %s was not removed", gone)
		}
	}

	b, err := Open(newest)
	if err != nil {
		t.Fatalf("open newest backup: %v", err)
	}
	defer b.Close()
	got, err := b.Accounts()
	if err != nil || len(got) != 1 || got[0].ID != validAccount().ID {
		t.Fatalf("backup accounts = %v, %v", got, err)
	}
}

// foreign_keys, busy_timeout and journal_mode must hold on every pooled
// connection, not only the first one opened.
func TestPragmasOnEveryConnection(t *testing.T) {
	l := openTemp(t)
	l.db.SetMaxIdleConns(0) // each Conn below is closed on release, so the next one is brand new
	ctx := context.Background()
	for i := range 3 {
		conn, err := l.db.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var fk, busy int
		var mode string
		if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busy); err != nil {
			t.Fatal(err)
		}
		if err := conn.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if fk != 1 || busy != 5000 || mode != "wal" {
			t.Errorf("connection %d: foreign_keys=%d busy_timeout=%d journal_mode=%q, want 1, 5000, wal", i, fk, busy, mode)
		}
	}
	if closed := l.db.Stats().MaxIdleClosed; closed < 3 {
		t.Errorf("only %d connections were closed on release, so the test did not use fresh connections", closed)
	}
}

func TestOpenPathWithURICharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a b#c%d.db")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("ledger not created at the requested path: %v", err)
	}
}

func TestBackupSameSecond(t *testing.T) {
	l := openTemp(t)
	dir := t.TempDir()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	seen := map[string]bool{}
	for range 3 {
		p, err := l.Backup(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		if seen[p] {
			t.Fatalf("backup path %s returned twice", p)
		}
		seen[p] = true
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.db"))
	if len(files) != 3 {
		t.Fatalf("%d backups, want 3", len(files))
	}
}

func TestBackupNamedInUTC(t *testing.T) {
	l := openTemp(t)
	zone := time.FixedZone("JST", 9*3600)
	p, err := l.Backup(t.TempDir(), time.Date(2026, 11, 26, 8, 0, 0, 0, zone))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := filepath.Base(p), "finex-20261125-230000.db"; got != want {
		t.Errorf("backup name = %s, want %s", got, want)
	}
}

// Same-second backups sort after the plain name, so pruning treats them as
// newer: of 22 made in one second, the plain one and "-001" are the two to go.
func TestBackupPruneOrdersSameSecond(t *testing.T) {
	l := openTemp(t)
	dir := t.TempDir()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	var paths []string
	for range 22 {
		p, err := l.Backup(dir, now)
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	for i, p := range paths {
		_, err := os.Stat(p)
		if gone := err != nil; gone != (i < 2) {
			t.Errorf("backup %d (%s): removed = %v, want %v", i, filepath.Base(p), gone, i < 2)
		}
	}
}

// v4File builds a ledger file at user_version 4 holding one exported row
// (categorized "Rent", in a batch) and one uncategorized row.
func v4File(t *testing.T) string {
	return fileAt(t, 4, `
		INSERT INTO accounts VALUES ('chq', 'Sample Bank', 'chequing', '["sample-csv"]', 'CAD', 'Sample Chequing', '1111', '');
		INSERT INTO categories VALUES (0, 'Rent');
		INSERT INTO files VALUES ('f1', 'sample.csv', 'sample-csv', '2024-07-01T00:00:00Z');
		INSERT INTO statements (id, file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note)
			VALUES (1, 'f1', 'chq', 'content', '2024-06-01', '2024-06-30', 100000, 40000, '[]', '');
		INSERT INTO batches (id, account_id, opening, confirmed_at, anchor) VALUES (1, 'chq', 100000, '2024-07-02T00:00:00Z', '2024-06-01');
		INSERT INTO txns (statement_id, account_id, position, date, posted, amount, description, source_id,
			foreign_amount, foreign_currency, rate, category, labels, batch_id) VALUES
			(1, 'chq', 0, '2024-06-01', '', -50000, 'SAMPLE RENT', '', 0, '', '', 'Rent', '["home"]', 1),
			(1, 'chq', 1, '2024-06-15', '', -10000, 'SAMPLE SHOP', '', 0, '', '', '', '[]', NULL);`)
}

// fileAt builds a ledger file at user_version v, running the first v
// migrations and then seed, and returns its path.
func fileAt(t *testing.T, v int, seed string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "finex.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range migrations[:v] {
		if err := m(tx); err != nil {
			t.Fatalf("migration %d: %v", i+1, err)
		}
	}
	if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d;", v) + seed); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMigrateV4LedgerWithExports(t *testing.T) {
	l, err := Open(v4File(t))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if got := userVersion(t, l); got != len(migrations) {
		t.Fatalf("user_version = %d, want %d", got, len(migrations))
	}
	txns, err := l.Txns("chq")
	if err != nil {
		t.Fatal(err)
	}
	if len(txns) != 2 {
		t.Fatalf("%d txns, want 2", len(txns))
	}
	if x := txns[0]; x.Category != "Rent" || !slices.Equal(x.Labels, []string{"home"}) || x.BatchID != 1 || x.Amount != -50000 {
		t.Errorf("exported row = %+v", x)
	}
	if x := txns[1]; x.Category != "" || x.Labels != nil || x.BatchID != 0 || x.Held {
		t.Errorf("unexported row = %+v", x)
	}
	if ps, err := l.Pairs(); err != nil || len(ps) != 0 {
		t.Errorf("Pairs = %+v, %v", ps, err)
	}
}

// TestMigrateBackfillsRuleID: an unexported categorized row gets a rule id
// only when exactly one category rule matches it and that rule's category and
// labels are on the row. Rule ids survive the rules table's rebuild.
func TestMigrateBackfillsRuleID(t *testing.T) {
	l, err := Open(fileAt(t, 7, `
		INSERT INTO accounts VALUES ('chq', 'Sample Bank', 'chequing', '["sample-csv"]', 'CAD', 'Sample Chequing', '1111', '');
		INSERT INTO categories VALUES (0, 'Food'), (1, 'Rent');
		INSERT INTO files VALUES ('f1', 'sample.csv', 'sample-csv', '2024-07-01T00:00:00Z');
		INSERT INTO statements (id, file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note)
			VALUES (1, 'f1', 'chq', 'content', '2024-06-01', '2024-06-30', NULL, NULL, '[]', '');
		INSERT INTO batches (id, account_id, opening, confirmed_at, anchor) VALUES (1, 'chq', NULL, '2024-07-02T00:00:00Z', '2024-06-01');
		INSERT INTO rules (id, mode, pattern, category, labels) VALUES
			(2, 'contains', 'cafe', 'Food', '["Trip"]'),
			(5, 'contains', 'landlord', 'Rent', '[]'),
			(6, 'exact', 'sample landlord two', 'Food', '[]'),
			(7, 'contains', 'shop', '', '["Extra"]');
		INSERT INTO txns (statement_id, account_id, position, date, posted, amount, description, source_id,
			foreign_amount, foreign_currency, rate, category, labels, batch_id) VALUES
			(1, 'chq', 0, '2024-06-01', '', -100, 'SAMPLE CAFE', '', 0, '', '', 'Food', '["trip","Home"]', NULL),
			(1, 'chq', 1, '2024-06-02', '', -100, 'SAMPLE CAFE', '', 0, '', '', 'Food', '[]', NULL),
			(1, 'chq', 2, '2024-06-03', '', -100, 'SAMPLE CAFE', '', 0, '', '', 'Rent', '["Trip"]', NULL),
			(1, 'chq', 3, '2024-06-04', '', -100, 'SAMPLE LANDLORD TWO', '', 0, '', '', 'Rent', '[]', NULL),
			(1, 'chq', 4, '2024-06-05', '', -100, 'SAMPLE BAKERY', '', 0, '', '', 'Food', '[]', NULL),
			(1, 'chq', 5, '2024-06-06', '', -100, 'SAMPLE CAFE', '', 0, '', '', 'Food', '["Trip"]', 1),
			(1, 'chq', 6, '2024-06-07', '', -100, 'SAMPLE LANDLORD SHOP', '', 0, '', '', 'Rent', '[]', NULL),
			(1, 'chq', 7, '2024-06-08', '', -100, 'SAMPLE CAFE', '', 0, '', '', '', '["Trip"]', NULL);`))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []int64
	for _, x := range mustTxns(t, l, "chq") {
		got = append(got, x.RuleID)
	}
	// Labels case-insensitively held; rule label missing; other category;
	// two category rules match; no rule matches; exported; a labels-only
	// rule also matches; uncategorized.
	if want := []int64{2, 0, 0, 0, 0, 0, 5, 0}; !slices.Equal(got, want) {
		t.Errorf("RuleIDs = %v, want %v", got, want)
	}
}

// TestMigrateDropsTransferRules: Transfer belongs to pairing, so migration 9
// turns a Transfer rule into a labels-only rule, or deletes it when it has no
// labels, and hands the open rows those rules set back to the rules and
// pairing. Exported rows and pairing's Transfer rows stay.
func TestMigrateDropsTransferRules(t *testing.T) {
	l, err := Open(fileAt(t, 8, `
		INSERT INTO accounts VALUES ('chq', 'Sample Bank', 'chequing', '["sample-csv"]', 'CAD', 'Sample Chequing', '1111', '');
		INSERT INTO categories VALUES (0, 'Transfer');
		INSERT INTO files VALUES ('f1', 'sample.csv', 'sample-csv', '2024-07-01T00:00:00Z');
		INSERT INTO statements (id, file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note)
			VALUES (1, 'f1', 'chq', 'content', '2024-06-01', '2024-06-30', NULL, NULL, '[]', '');
		INSERT INTO batches (id, account_id, opening, confirmed_at, anchor) VALUES (1, 'chq', NULL, '2024-07-02T00:00:00Z', '2024-06-01');
		INSERT INTO rules (id, mode, pattern, category, labels) VALUES
			(1, 'contains', 'sample out', 'Transfer', '[]'),
			(2, 'contains', 'sample fee', 'Transfer', '["Bank"]');
		INSERT INTO txns (statement_id, account_id, position, date, posted, amount, description, source_id,
			foreign_amount, foreign_currency, rate, category, labels, batch_id, rule_id) VALUES
			(1, 'chq', 0, '2024-06-01', '', -100, 'SAMPLE OUT', '', 0, '', '', 'Transfer', '[]', NULL, 1),
			(1, 'chq', 1, '2024-06-02', '', -100, 'SAMPLE OUT', '', 0, '', '', 'Transfer', '[]', 1, 1),
			(1, 'chq', 2, '2024-06-03', '', -100, 'SAMPLE OUT', '', 0, '', '', 'Transfer', '[]', NULL, NULL);`))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []string
	for _, x := range mustTxns(t, l, "chq") {
		got = append(got, fmt.Sprintf("%s/%d", x.Category, x.RuleID))
	}
	if want := []string{"/0", "Transfer/1", "Transfer/0"}; !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	rules, err := l.Rules()
	if want := []Rule{{ID: 2, Mode: Contains, Pattern: "sample fee", Labels: []string{"Bank"}}}; err != nil || !reflect.DeepEqual(rules, want) {
		t.Errorf("rules = %+v, %v; want %+v", rules, err, want)
	}
}

// TestMigrateV10KeepsRules: migration 11 only adds backfill_marks, so a
// version 10 ledger's rules, amount bounds included, come through unchanged.
func TestMigrateV10KeepsRules(t *testing.T) {
	l, err := Open(fileAt(t, 10, `
		INSERT INTO rules (id, mode, pattern, category, labels, min_amount, max_amount) VALUES
			(3, 'contains', 'sample cafe', 'Food', '["Trip"]', 100, 5000);`))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	lo, hi := int64(100), int64(5000)
	rules, err := l.Rules()
	if want := []Rule{{ID: 3, Mode: Contains, Pattern: "sample cafe", Category: "Food", Labels: []string{"Trip"}, Min: &lo, Max: &hi}}; err != nil || !reflect.DeepEqual(rules, want) {
		t.Errorf("rules = %+v, %v; want %+v", rules, err, want)
	}
	if ms, err := l.BackfillMarks("chq"); err != nil || ms != nil {
		t.Errorf("BackfillMarks = %+v, %v", ms, err)
	}
}

// TestMigrateV7KeepsPairs: from version 7, a live pair's sides keep Transfer
// though a Transfer rule matches them, an unpaired row that rule set is
// cleared, and a row whose category left the list stays manual.
func TestMigrateV7KeepsPairs(t *testing.T) {
	l, err := Open(fileAt(t, 7, `
		INSERT INTO accounts VALUES
			('chq', 'Sample Bank', 'chequing', '["sample-csv"]', 'CAD', 'Sample Chequing', '1111', ''),
			('sav', 'Sample Bank', 'savings', '["sample-csv"]', 'CAD', 'Sample Savings', '2222', '');
		INSERT INTO categories VALUES (0, 'Transfer'), (1, 'Food');
		INSERT INTO files VALUES ('f1', 'sample.csv', 'sample-csv', '2024-07-01T00:00:00Z');
		INSERT INTO statements (id, file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note) VALUES
			(1, 'f1', 'chq', 'content', '2024-06-01', '2024-06-30', NULL, NULL, '[]', ''),
			(2, 'f1', 'sav', 'content', '2024-06-01', '2024-06-30', NULL, NULL, '[]', '');
		INSERT INTO rules (id, mode, pattern, category, labels) VALUES
			(1, 'contains', 'sample move', 'Transfer', '[]'),
			(2, 'contains', 'sample gym', 'Gym', '[]');
		INSERT INTO txns (id, statement_id, account_id, position, date, posted, amount, description, source_id,
			foreign_amount, foreign_currency, rate, category, labels, batch_id) VALUES
			(1, 1, 'chq', 0, '2024-06-01', '', -100, 'SAMPLE MOVE', '', 0, '', '', 'Transfer', '[]', NULL),
			(2, 2, 'sav', 0, '2024-06-01', '', 100, 'SAMPLE MOVE', '', 0, '', '', 'Transfer', '[]', NULL),
			(3, 1, 'chq', 1, '2024-06-02', '', -200, 'SAMPLE MOVE', '', 0, '', '', 'Transfer', '[]', NULL),
			(4, 1, 'chq', 2, '2024-06-03', '', -300, 'SAMPLE GYM', '', 0, '', '', 'Gym', '[]', NULL);
		INSERT INTO pairs (out_id, in_id, how, made_at) VALUES (1, 2, 'amount', '2024-07-01T00:00:00Z');`))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	var got []string
	for _, a := range []string{"chq", "sav"} {
		for _, x := range mustTxns(t, l, a) {
			got = append(got, fmt.Sprintf("%d %s/%d", x.ID, x.Category, x.RuleID))
		}
	}
	if want := []string{"1 Transfer/0", "3 /0", "4 Gym/0", "2 Transfer/0"}; !slices.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if ps, err := l.Pairs(); err != nil || len(ps) != 1 {
		t.Errorf("Pairs = %+v, %v; want the pair kept", ps, err)
	}
}

// TestOpenClearsHeld: a saved export doesn't outlive the app, so reopening
// the ledger releases its rows.
func TestOpenClearsHeld(t *testing.T) {
	path := v4File(t)
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	txns, err := l.Txns("chq")
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Hold([]int64{txns[1].ID}); err != nil {
		t.Fatal(err)
	}
	l.Close()
	if l, err = Open(path); err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if txns, err = l.Txns("chq"); err != nil || txns[1].Held {
		t.Errorf("after reopen: %+v, %v; want the row not held", txns, err)
	}
}

// TestRealLedgerCopyMigrates opens a copy of the real ledger, when provided.
// It reports pass or fail only: no value from the file is printed.
func TestRealLedgerCopyMigrates(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	src, err := os.ReadFile(filepath.Join(dir, "ledger", "finex.db"))
	if err != nil {
		t.Skip("no ledger/finex.db in FINEX_PRIVATE_SAMPLES")
	}
	path := filepath.Join(t.TempDir(), "finex.db")
	if err := os.WriteFile(path, src, 0o600); err != nil {
		t.Fatal("copying the ledger failed")
	}
	// Exported rows, and live pairs' sides that hold Transfer (none before
	// migration 5 made pairs).
	counts := func(db *sql.DB) [2]int {
		var n [2]int
		if err := db.QueryRow(`SELECT COUNT(*) FROM txns WHERE batch_id IS NOT NULL`).Scan(&n[0]); err != nil {
			t.Fatal("counting exported rows failed")
		}
		err := db.QueryRow(`SELECT COUNT(*) FROM txns WHERE category = 'Transfer' AND ` + paired).Scan(&n[1])
		if err != nil && !strings.Contains(err.Error(), "no such table: pairs") {
			t.Fatal("counting paired rows failed")
		}
		return n
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal("opening the copy failed")
	}
	before := counts(raw)
	raw.Close()
	l, err := Open(path)
	if err != nil {
		t.Fatal("Open failed on the copy")
	}
	defer l.Close()
	if userVersion(t, l) != len(migrations) {
		t.Fatal("the copy did not reach the current user_version")
	}
	if after := counts(l.db); after != before {
		t.Fatalf("counts of exported rows and paired Transfer rows went from %v to %v", before, after)
	}
}

func TestAtomic(t *testing.T) {
	l := pairLedger(t)
	c, v := visaPayment(t, l)
	boom := errors.New("boom")
	// fn's error rolls back every write in it, and the tx ledger sees its own writes.
	err := l.Atomic(func(tx *Ledger) error {
		if err := tx.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}}, nil, at); err != nil {
			t.Fatal(err)
		}
		if len(mustPairs(t, tx)) != 1 {
			t.Error("the transaction doesn't see its own pair")
		}
		if err := tx.SetSetting("k", "v"); err != nil {
			t.Fatal(err)
		}
		return boom
	})
	if err != boom {
		t.Fatalf("Atomic = %v, want boom", err)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("Pairs after rollback = %+v", ps)
	}
	if s, _ := l.Setting("k"); s != "" {
		t.Errorf("Setting after rollback = %q", s)
	}
	// A refused operation inside rolls back only its own writes; the rest commit.
	err = l.Atomic(func(tx *Ledger) error {
		if err := tx.AddPairs([]NewPair{{OutID: c, InID: v, How: ByAmount}, {OutID: 0, InID: v, How: ByAmount}}, nil, at); err == nil {
			t.Error("AddPairs with a zero ID succeeded")
		}
		return tx.SetSetting("k", "v")
	})
	if err != nil {
		t.Fatal(err)
	}
	if ps := mustPairs(t, l); len(ps) != 0 {
		t.Errorf("the refused AddPairs left %+v", ps)
	}
	if got := row(t, l, c).Category; got != "" {
		t.Errorf("the refused AddPairs left Category %q", got)
	}
	if s, _ := l.Setting("k"); s != "v" {
		t.Errorf("Setting after commit = %q, want v", s)
	}
}

// wantAtomicClean fails the test unless the setting k and the mirror_refusals
// table are empty and the ledger can start another Atomic.
func wantAtomicClean(t *testing.T, l *Ledger) {
	t.Helper()
	if s, _ := l.Setting("k"); s != "" {
		t.Errorf("Setting k = %q, want nothing stored", s)
	}
	var n int
	if err := l.db.QueryRow("SELECT COUNT(*) FROM mirror_refusals").Scan(&n); err != nil || n != 0 {
		t.Errorf("mirror_refusals has %d rows (err %v), want none", n, err)
	}
	if err := l.Atomic(func(tx *Ledger) error { return tx.SetSetting("next", "v") }); err != nil {
		t.Errorf("Atomic after the failure = %v, want a usable ledger", err)
	}
}

// TestAtomicCommitFails: a COMMIT the database refuses stores nothing,
// returns its error, and leaves the connection free.
func TestAtomicCommitFails(t *testing.T) {
	l := openTemp(t)
	err := l.Atomic(func(tx *Ledger) error {
		if err := tx.SetSetting("k", "v"); err != nil {
			t.Fatal(err)
		}
		// A key broken while this is on is checked only at COMMIT.
		if _, err := tx.q().Exec("PRAGMA defer_foreign_keys = 1"); err != nil {
			t.Fatal(err)
		}
		_, err := tx.q().Exec("INSERT INTO mirror_refusals (txn_id, account_id) VALUES (999, 'nobody')")
		return err
	})
	if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Fatalf("Atomic = %v, want the failed commit", err)
	}
	wantAtomicClean(t, l)
}

// TestAtomicPanicRollsBack: a panic in fn passes through Atomic, which
// rolls the transaction back first.
func TestAtomicPanicRollsBack(t *testing.T) {
	l := openTemp(t)
	func() {
		defer func() {
			if r := recover(); r != "boom" {
				t.Errorf("recovered %v, want the panic to pass through", r)
			}
		}()
		l.Atomic(func(tx *Ledger) error {
			if err := tx.SetSetting("k", "v"); err != nil {
				t.Fatal(err)
			}
			panic("boom")
		})
	}()
	wantAtomicClean(t, l)
}

// TestIsStorageError: failures of the database itself are told from
// refusals of the data, which are constraint errors or plain Go errors.
func TestIsStorageError(t *testing.T) {
	l := openTemp(t)
	_, noTable := l.db.Exec("SELECT * FROM nowhere")
	if _, err := l.db.Exec("INSERT INTO settings (key, value) VALUES ('k', 'v')"); err != nil {
		t.Fatal(err)
	}
	_, unique := l.db.Exec("INSERT INTO settings (key, value) VALUES ('k', 'w')")
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"no such table", noTable, true},
		{"wrapped", fmt.Errorf("save: %w", noTable), true},
		{"closed pool", sql.ErrConnDone, true},
		{"unique constraint", unique, false},
		{"plain refusal", errors.New("account Kind is not supported"), false},
		{"nil", nil, false},
	}
	for _, tc := range tests {
		if got := IsStorageError(tc.err); got != tc.want {
			t.Errorf("%s: IsStorageError = %v, want %v", tc.name, got, tc.want)
		}
	}
}
