package ledger

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// FileRecord is one ingested file, keyed by the SHA-256 of its bytes.
type FileRecord struct {
	SHA, Name, ParserID string
	IngestedAt          time.Time
	FileSource
}

// FileSource is where an ingested file was read from and how it was
// committed. It is empty for files ingested before finex kept it and for a
// mirrored wallet's generated files.
type FileSource struct {
	Path  string
	Entry string // the file's name inside the zip at Path; "" for a plain file
	Auto  bool   // committed from the statement folder without a click
}

// FileSHA returns the hex SHA-256 of a file's bytes: the key of its FileRecord.
func FileSHA(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// StatementRecord is one parsed statement ready to store: the account it was
// matched to, how that match was made, and the reconciliation problems found.
type StatementRecord struct {
	AccountID string
	IDMethod  string // content | filename | manual; overrides St.IDMethod
	St        statement.Statement
	Problems  []string
}

// IngestResult counts the transactions of one Ingest: rows stored for the
// first time, and rows whose source id was already stored with the same details.
type IngestResult struct{ New, AlreadyKnown int }

// ErrConflict means a transaction id is already stored with a different date,
// amount or description, as when a corrected statement is downloaded again.
var ErrConflict = errors.New("ledger: same transaction id with different details")

// Ingest stores a file and its statements in one SQL transaction. Any error,
// including ErrConflict, leaves the ledger as it was.
//
// A SourceID the account already has is not stored again: it is AlreadyKnown
// when date, amount and description match, ErrConflict otherwise. A SourceID
// repeated for one account within this call is ErrConflict, since the balance
// counted both rows. Rows without a SourceID are always stored.
func (l *Ledger) Ingest(f FileRecord, sts []StatementRecord) (IngestResult, error) {
	var res IngestResult
	for i, rec := range sts {
		switch rec.IDMethod {
		case "content", "filename", "manual":
		default:
			return res, fmt.Errorf("statement %d: IDMethod %q is not content, filename or manual", i, rec.IDMethod)
		}
	}
	tx, err := l.begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	var earlier string
	err = tx.QueryRow(`SELECT name FROM files WHERE sha=?`, f.SHA).Scan(&earlier)
	if err == nil {
		return res, fmt.Errorf("file %q is already ingested, as %q", f.Name, earlier)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return res, err
	}
	if _, err := tx.Exec(`INSERT INTO files (sha, name, parser_id, ingested_at, path, entry, auto) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		f.SHA, f.Name, f.ParserID, formatInstant(f.IngestedAt), f.Path, f.Entry, f.Auto); err != nil {
		return res, err
	}
	type key struct{ account, id string }
	seen := map[key]bool{}
	for _, rec := range sts {
		st := rec.St
		r, err := tx.Exec(`INSERT INTO statements (file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, '')`,
			f.SHA, rec.AccountID, rec.IDMethod, formatDate(st.From), formatDate(st.To),
			nullMinor(st.Opening), nullMinor(st.Closing), jsonList(rec.Problems))
		if err != nil {
			return res, err
		}
		stID, err := r.LastInsertId()
		if err != nil {
			return res, err
		}
		for pos, x := range st.Txns {
			if x.SourceID != "" {
				k := key{rec.AccountID, x.SourceID}
				if seen[k] {
					return res, fmt.Errorf("%w: id %q appears more than once in file %q", ErrConflict, x.SourceID, f.Name)
				}
				seen[k] = true
			}
			known, err := alreadyKnown(tx, rec.AccountID, st.Currency, x)
			if err != nil {
				return res, err
			}
			if known {
				res.AlreadyKnown++
				continue
			}
			if _, err := tx.Exec(`INSERT INTO txns (statement_id, account_id, position, date, posted, amount, description,
				source_id, foreign_amount, foreign_currency, rate, category, labels)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', '[]')`,
				stID, rec.AccountID, pos, formatDate(x.Date), formatDate(x.Posted), x.Amount, x.Description,
				x.SourceID, x.ForeignAmount, x.ForeignCurrency, x.Rate); err != nil {
				return res, err
			}
			res.New++
		}
	}
	if err := tx.Commit(); err != nil {
		return IngestResult{}, err
	}
	return res, nil
}

// alreadyKnown reports whether account already stores x's SourceID with the
// same date, amount and description. A stored row that differs is ErrConflict.
func alreadyKnown(tx *txn, account, currency string, x statement.Txn) (bool, error) {
	if x.SourceID == "" {
		return false, nil
	}
	var date, desc string
	var amount money.Minor
	err := tx.QueryRow(`SELECT date, amount, description FROM txns WHERE account_id=? AND source_id=?`,
		account, x.SourceID).Scan(&date, &amount, &desc)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if date == formatDate(x.Date) && amount == x.Amount && desc == x.Description {
		return true, nil
	}
	d, _ := money.DecimalsOf(currency)
	return false, fmt.Errorf("%w: id %q is stored as %s on %s and now reads %s on %s",
		ErrConflict, x.SourceID, money.Format(amount, d), date, money.Format(x.Amount, d), formatDate(x.Date))
}

// FileBySHA returns the ingested file with the given SHA, and false if there is none.
func (l *Ledger) FileBySHA(sha string) (FileRecord, bool, error) {
	var f FileRecord
	var at string
	err := l.q().QueryRow(`SELECT sha, name, parser_id, ingested_at, path, entry, auto FROM files WHERE sha=?`, sha).
		Scan(&f.SHA, &f.Name, &f.ParserID, &at, &f.Path, &f.Entry, &f.Auto)
	if errors.Is(err, sql.ErrNoRows) {
		return FileRecord{}, false, nil
	}
	if err != nil {
		return FileRecord{}, false, err
	}
	if f.IngestedAt, err = parseInstant(at); err != nil {
		return FileRecord{}, false, fmt.Errorf("file %q ingested_at: %w", sha, err)
	}
	return f, true, nil
}

// Statement is one stored statement. Problems are the reconciliation problems
// found at ingest; AcceptNote is the user's reason for accepting them anyway.
type Statement struct {
	ID                 int64
	FileSHA, AccountID string
	From, To           time.Time // dates at UTC midnight
	Opening, Closing   *money.Minor
	Problems           []string
	AcceptNote         string
}

// Statements returns the account's statements ordered by From.
func (l *Ledger) Statements(accountID string) ([]Statement, error) {
	return queryAll(l.q(), `SELECT id, file_sha, account_id, from_date, to_date, opening, closing, problems, accept_note
		FROM statements WHERE account_id=? ORDER BY from_date, id`, func(r scanner) (Statement, error) {
		var s Statement
		var from, to, problems string
		var opening, closing sql.NullInt64
		err := r.Scan(&s.ID, &s.FileSHA, &s.AccountID, &from, &to, &opening, &closing, &problems, &s.AcceptNote)
		if err != nil {
			return s, err
		}
		if s.From, err = parseDate(from); err != nil {
			return s, err
		}
		if s.To, err = parseDate(to); err != nil {
			return s, err
		}
		s.Opening, s.Closing = minorPtr(opening), minorPtr(closing)
		if s.Problems, err = parseList(problems); err != nil {
			return s, fmt.Errorf("statement %d problems: %w", s.ID, err)
		}
		return s, nil
	}, accountID)
}

// Accept records the user's note for accepting a statement's problems. The
// note must not be blank.
func (l *Ledger) Accept(statementID int64, note string) error {
	note = strings.TrimSpace(note)
	if note == "" {
		return errors.New("accepting a statement needs a note")
	}
	res, err := l.q().Exec(`UPDATE statements SET accept_note=? WHERE id=?`, note, statementID)
	if err != nil {
		return err
	}
	return mustAffect(res, fmt.Sprintf("statement %d does not exist", statementID))
}

// Txn is one stored transaction. Position is its index in its statement.
type Txn struct {
	ID, StatementID int64
	AccountID       string
	Position        int
	Date, Posted    time.Time // dates at UTC midnight; Posted may be zero
	Amount          money.Minor
	Description     string
	SourceID        string
	ForeignAmount   money.Minor // printed magnitude, always positive; 0 when not foreign
	ForeignCurrency string
	Rate            string
	Category        string
	Labels          []string
	RuleID          int64  // the rule that set Category; 0 = set by hand, by pairing, or uncategorized
	BatchID         int64  // 0 = not exported
	Held            bool   // in a saved export not yet confirmed; see Hold
	Format          string // parser ID of the file the row came from
}

// Txns returns the account's transactions ordered by Date, then statement and
// position.
func (l *Ledger) Txns(accountID string) ([]Txn, error) {
	return queryAll(l.q(), `SELECT t.id, t.statement_id, t.account_id, t.position, t.date, t.posted, t.amount, t.description,
		t.source_id, t.foreign_amount, t.foreign_currency, t.rate, t.category, t.labels, t.rule_id, t.batch_id, t.held, f.parser_id
		FROM txns t JOIN statements s ON s.id = t.statement_id JOIN files f ON f.sha = s.file_sha
		WHERE t.account_id=? ORDER BY t.date, t.statement_id, t.position`, func(r scanner) (Txn, error) {
		var x Txn
		var date, posted, labels string
		var rule, batch sql.NullInt64
		err := r.Scan(&x.ID, &x.StatementID, &x.AccountID, &x.Position, &date, &posted, &x.Amount, &x.Description,
			&x.SourceID, &x.ForeignAmount, &x.ForeignCurrency, &x.Rate, &x.Category, &labels, &rule, &batch, &x.Held, &x.Format)
		if err != nil {
			return x, err
		}
		if x.Date, err = parseDate(date); err != nil {
			return x, err
		}
		if x.Posted, err = parseDate(posted); err != nil {
			return x, err
		}
		if x.Labels, err = parseList(labels); err != nil {
			return x, fmt.Errorf("txn %d labels: %w", x.ID, err)
		}
		x.RuleID, x.BatchID = rule.Int64, batch.Int64
		return x, nil
	}, accountID)
}

// CategoryChange is the category and labels to write to one transaction.
type CategoryChange struct {
	ID       int64
	Category string
	Labels   []string
	RuleID   int64 // the rule that chose Category; 0 for a change by hand
}

// SetCategoryEach writes each change's Category, Labels and RuleID verbatim,
// in one SQL transaction. RuleID 0 marks the change as made by hand. An empty list or an unknown id is an
// error, and nothing is written.
func (l *Ledger) SetCategoryEach(changes []CategoryChange) error {
	if len(changes) == 0 {
		return errors.New("no category changes given")
	}
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range changes {
		res, err := tx.Exec(`UPDATE txns SET category=?, labels=?, rule_id=NULLIF(?, 0) WHERE id=?`,
			c.Category, jsonList(c.Labels), c.RuleID, c.ID)
		if err != nil {
			return err
		}
		if err := mustAffect(res, fmt.Sprintf("transaction %d does not exist", c.ID)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ExportAnchor returns the anchor stored on the account's first batch, and
// false if the account has never been exported.
func (l *Ledger) ExportAnchor(accountID string) (time.Time, bool, error) {
	var anchor string
	err := l.q().QueryRow(`SELECT anchor FROM batches WHERE account_id=? ORDER BY id LIMIT 1`, accountID).Scan(&anchor)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	if anchor == "" {
		return time.Time{}, false, fmt.Errorf("account %q was exported without an anchor date", accountID)
	}
	t, err := parseDate(anchor)
	return t, err == nil, err
}

// ExportOpening returns the opening amount stored on the account's first
// batch, 0 when none was stored, and false if the account has never been
// exported.
func (l *Ledger) ExportOpening(accountID string) (money.Minor, bool, error) {
	var opening sql.NullInt64
	err := l.q().QueryRow(`SELECT opening FROM batches WHERE account_id=? ORDER BY id LIMIT 1`, accountID).Scan(&opening)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return money.Minor(opening.Int64), true, nil
}

// HasBatch reports whether any export batch has been confirmed for the account.
func (l *Ledger) HasBatch(accountID string) (bool, error) {
	return exists(l.q(), `SELECT 1 FROM batches WHERE account_id=?`, accountID)
}

// ConfirmBatch records that the listed transactions were exported, with the
// wallet's starting amount on its first export (nil when zero or later),
// and returns the new batch id. The account's first batch must carry anchor,
// the From of the statement whose Opening it used; later batches ignore it.
// Every id must be an unexported transaction of the account, listed once, and
// the list must not be empty; otherwise nothing is written. The first batch
// also takes every other unexported row of the account posted (or, with no
// posting date, dated) before anchor, since the opening already counts it.
func (l *Ledger) ConfirmBatch(accountID string, txnIDs []int64, opening *money.Minor, anchor, at time.Time) (int64, error) {
	// An empty batch would make HasBatch true and fix the starting amount with nothing exported.
	if len(txnIDs) == 0 {
		return 0, errors.New("a batch needs at least one transaction")
	}
	seen := map[int64]bool{}
	for _, id := range txnIDs {
		if seen[id] {
			return 0, fmt.Errorf("transaction %d is listed more than once", id)
		}
		seen[id] = true
	}
	tx, err := l.begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	exported, err := exists(tx, `SELECT 1 FROM batches WHERE account_id=?`, accountID)
	if err != nil {
		return 0, err
	}
	stored := ""
	if !exported {
		if anchor.IsZero() {
			return 0, errors.New("the first batch needs the anchor date of its opening balance")
		}
		stored = formatDate(anchor)
	}
	res, err := tx.Exec(`INSERT INTO batches (account_id, opening, anchor, confirmed_at) VALUES (?, ?, ?, ?)`,
		accountID, nullMinor(opening), stored, formatInstant(at))
	if err != nil {
		return 0, err
	}
	batch, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for _, id := range txnIDs {
		res, err := tx.Exec(`UPDATE txns SET batch_id=? WHERE id=? AND account_id=? AND batch_id IS NULL`, batch, id, accountID)
		if err != nil {
			return 0, err
		}
		if err := mustAffect(res, fmt.Sprintf("transaction %d is not an unexported transaction of account %q", id, accountID)); err != nil {
			return 0, err
		}
	}
	if !exported {
		// The opening already counts rows posted before the anchor, including
		// ones stored after the build; they must never be exported.
		if _, err := tx.Exec(`UPDATE txns SET batch_id=? WHERE account_id=? AND batch_id IS NULL
			AND COALESCE(NULLIF(posted, ''), date) < ?`, batch, accountID, stored); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return batch, nil
}

// Hold marks ids as the rows of saved exports the user hasn't confirmed yet,
// replacing the earlier set; nil clears it. Pairing treats a held row as
// exported: its category and pairs stay as they are in the saved file. Open
// clears the set, since a saved export lives only as long as the app. A zero
// or unknown id is refused, and nothing is written.
func (l *Ledger) Hold(ids []int64) error {
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE txns SET held=0 WHERE held=1`); err != nil {
		return err
	}
	for _, id := range ids {
		if id == 0 {
			return errors.New("transaction id is zero")
		}
		res, err := tx.Exec(`UPDATE txns SET held=1 WHERE id=?`, id)
		if err != nil {
			return err
		}
		if err := mustAffect(res, fmt.Sprintf("transaction %d does not exist", id)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ResetExports forgets all export history in one transaction: every row loses
// its batch and hold, and the batches (with their openings and anchors) are
// deleted. Statements, rows, categories, labels, rules and pairs stay. Take
// BackupExportReset first.
func (l *Ledger) ResetExports() error {
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE txns SET batch_id=NULL, held=0`); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM batches`); err != nil {
		return err
	}
	return tx.Commit()
}

// RemovedFile is what RemoveFile deleted: the file's name and how many
// statements and rows it held.
type RemovedFile struct {
	Name             string
	Statements, Rows int
}

// fileRows selects the ids of the rows of file ?1, for removePairs.
const fileRows = `SELECT t.id FROM txns t JOIN statements s ON s.id = t.statement_id WHERE s.file_sha=?1`

// RemoveFile deletes ingested file sha in one SQL transaction: its statements
// with their accept notes and backfill marks, their rows, the pairs touching
// those rows and the rows generated from them in mirrored wallets (see
// removePairs), and the file record. Rules, pair rules and categories stay.
// It refuses an empty or unknown sha, a mirrored wallet's generated rows, and
// a file with a row that is exported or held, or mirrored into a row that
// is; then nothing is written.
func (l *Ledger) RemoveFile(sha string) (RemovedFile, error) {
	var res RemovedFile
	if sha == "" {
		return res, errors.New("no file given")
	}
	tx, err := l.begin()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	var parser string
	var exported bool
	err = tx.QueryRow(`SELECT name, parser_id, EXISTS (SELECT 1 FROM txns WHERE id IN (`+fileRows+`) AND (batch_id IS NOT NULL OR held = 1))
		FROM files WHERE sha=?1`, sha).Scan(&res.Name, &parser, &exported)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return res, errors.New("this file is not imported any more; reload the wallet")
	case err != nil:
		return res, err
	case parser == string(ByMirror):
		return res, errors.New("a mirrored wallet's rows come from its tracked rows; undo them on the Transfers tab")
	case exported:
		return res, fmt.Errorf("%q has rows already exported or in a saved export; use Reset export history for a fresh start", res.Name)
	}
	if err := removePairs(tx, fileRows, sha); err != nil {
		return res, err
	}
	stmts := `SELECT id FROM statements WHERE file_sha=?1`
	for _, q := range []struct {
		sql string
		n   *int
	}{
		{`DELETE FROM backfill_marks WHERE statement_id IN (` + stmts + `)`, nil},
		{`DELETE FROM txns WHERE statement_id IN (` + stmts + `)`, &res.Rows},
		{`DELETE FROM statements WHERE file_sha=?1`, &res.Statements},
		{`DELETE FROM files WHERE sha=?1`, nil},
	} {
		r, err := tx.Exec(q.sql, sha)
		if err != nil {
			return res, err
		}
		if q.n != nil {
			n, err := r.RowsAffected()
			if err != nil {
				return res, err
			}
			*q.n = int(n)
		}
	}
	return res, tx.Commit()
}

// mustAffect returns an error with text msg when res changed no row.
func mustAffect(res sql.Result, msg string) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return errors.New(msg)
	}
	return nil
}

// querier is the methods shared by *sql.DB and *sql.Tx.
type querier interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// queryAll runs query on db (or a transaction) and returns one value per row,
// made by scan. No rows gives nil.
func queryAll[T any](db querier, query string, scan func(scanner) (T, error), args ...any) ([]T, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// queryMap runs query on db and returns a map with one entry per row, made by
// scan. No rows gives an empty, non-nil map.
func queryMap[K comparable, V any](db querier, query string, scan func(scanner) (K, V, error), args ...any) (map[K]V, error) {
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[K]V{}
	for rows.Next() {
		k, v, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// exists reports whether query, a SELECT, returns any row.
func exists(q querier, query string, args ...any) (bool, error) {
	var ok bool
	err := q.QueryRow(`SELECT EXISTS (`+query+`)`, args...).Scan(&ok)
	return ok, err
}

// parseDate reads a stored YYYY-MM-DD date; "" is the zero time.
func parseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.DateOnly, s)
}

// formatInstant stores a moment as RFC 3339 in UTC.
func formatInstant(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// parseInstant reads a moment stored by formatInstant.
func parseInstant(s string) (time.Time, error) { return time.Parse(time.RFC3339Nano, s) }

func nullMinor(m *money.Minor) any {
	if m == nil {
		return nil
	}
	return int64(*m)
}

func minorPtr(n sql.NullInt64) *money.Minor {
	if !n.Valid {
		return nil
	}
	m := money.Minor(n.Int64)
	return &m
}

// jsonList stores a string list as a JSON array; nil is stored as "[]".
func jsonList(list []string) string {
	if len(list) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(list)
	return string(b)
}

// parseList reads a stored JSON array; an empty array reads back as nil.
func parseList(s string) ([]string, error) {
	var list []string
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, nil
	}
	return list, nil
}

// StatementFile is the file a statement came from, with how many statements
// and rows the whole file holds, in any account. Generated is a mirrored
// wallet's own file, which RemoveFile refuses. Path and Auto are the file's
// FileSource; Path is "" when unknown.
type StatementFile struct {
	SHA, Name        string
	Statements, Rows int
	Generated        bool
	Path             string
	Auto             bool
}

// StatementFiles maps each of the account's statement IDs to its file.
func (l *Ledger) StatementFiles(accountID string) (map[int64]StatementFile, error) {
	return queryMap(l.q(), `SELECT s.id, f.sha, f.name, f.path, f.auto, f.parser_id = ?,
		(SELECT COUNT(*) FROM statements x WHERE x.file_sha = f.sha),
		(SELECT COUNT(*) FROM txns t JOIN statements x ON x.id = t.statement_id WHERE x.file_sha = f.sha)
		FROM statements s JOIN files f ON f.sha = s.file_sha WHERE s.account_id=?`,
		func(r scanner) (id int64, f StatementFile, err error) {
			err = r.Scan(&id, &f.SHA, &f.Name, &f.Path, &f.Auto, &f.Generated, &f.Statements, &f.Rows)
			return id, f, err
		}, ByMirror, accountID)
}

// BatchDates maps each of the account's export batch IDs to the moment it was
// confirmed.
func (l *Ledger) BatchDates(accountID string) (map[int64]time.Time, error) {
	return queryMap(l.q(), `SELECT id, confirmed_at FROM batches WHERE account_id=?`,
		func(r scanner) (id int64, t time.Time, err error) {
			var at string
			if err = r.Scan(&id, &at); err != nil {
				return id, t, err
			}
			if t, err = parseInstant(at); err != nil {
				return id, t, fmt.Errorf("batch %d confirmed_at: %w", id, err)
			}
			return id, t, nil
		}, accountID)
}
