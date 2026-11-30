package ledger

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"finex/internal/statement"
)

// MirrorRefusal is a mirror the user undid: the tracked row is never sent to
// that mirrored wallet again.
type MirrorRefusal struct {
	TxnID     int64  // the tracked row
	AccountID string // the mirrored wallet it must not be sent to again
}

// AddMirrorRows writes, for each source row of a tracked account, the
// opposite row into mirrored account accountID and pairs the two (ByMirror),
// in one SQL transaction. The generated rows go in one generated file and
// statement, so every reader of txns handles them unchanged. Each source must
// be unexported, uncategorized or TransferCategory, in no pair, of the
// account's currency and not refused for it. A non-nil rule needs exactly one
// source. It returns the number of rows added; any refusal writes nothing.
func (l *Ledger) AddMirrorRows(accountID string, sourceIDs []int64, rule *PairRule, at time.Time) (int, error) {
	if accountID == "" {
		return 0, errors.New("account ID is empty")
	}
	if len(sourceIDs) == 0 {
		return 0, errors.New("no rows given to mirror")
	}
	if rule != nil && len(sourceIDs) != 1 {
		return 0, errors.New("a pair rule goes with exactly one mirrored row")
	}
	ids := slices.Clone(sourceIDs)
	slices.Sort(ids)
	if slices.Contains(ids, 0) {
		return 0, errors.New("transaction id is zero")
	}
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return 0, errors.New("a transaction is listed more than once")
	}

	tx, err := l.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var a Account
	err = tx.QueryRow(`SELECT kind, currency, wallet FROM accounts WHERE id=?`, accountID).Scan(&a.Kind, &a.Currency, &a.Wallet)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fmt.Errorf("account ID %q does not exist", accountID)
	}
	if err != nil {
		return 0, err
	}
	if a.Kind != statement.Mirrored {
		return 0, fmt.Errorf("wallet %q is not a mirrored wallet", a.Wallet)
	}
	srcs := make([]pairRow, len(ids))
	for i, id := range ids {
		r, err := loadRow(tx, id)
		if err != nil {
			return 0, err
		}
		switch {
		case r.kind == statement.Mirrored:
			return 0, fmt.Errorf("transaction %d is in a mirrored wallet", id)
		case r.currency != a.Currency:
			return 0, fmt.Errorf("transaction %d is in %s and wallet %q holds %s", id, r.currency, a.Wallet, a.Currency)
		case r.amount == 0:
			return 0, fmt.Errorf("transaction %d has no amount", id)
		case r.exported:
			return 0, fmt.Errorf("transaction %d is already in Spendee", id)
		case r.cat != "" && r.cat != TransferCategory:
			return 0, fmt.Errorf("transaction %d is categorized %q", id, r.cat)
		case r.paired:
			return 0, fmt.Errorf("transaction %d is already paired", id)
		}
		var refused bool
		if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM mirror_refusals WHERE txn_id=? AND account_id=?)`, id, accountID).Scan(&refused); err != nil {
			return 0, err
		}
		if refused {
			return 0, fmt.Errorf("transaction %d was unmirrored from wallet %q before", id, a.Wallet)
		}
		srcs[i] = r
	}
	if rule != nil {
		r, err := checkRule(tx, *rule, srcs[0], accountID)
		if err != nil {
			return 0, err
		}
		if err := insertRule(tx, r); err != nil {
			return 0, err
		}
	}

	key := []string{accountID}
	from, to := srcs[0].date, srcs[0].date
	for _, s := range srcs {
		key = append(key, strconv.FormatInt(s.id, 10))
		from, to = min(from, s.date), max(to, s.date)
	}
	sum := sha256.Sum256([]byte(strings.Join(key, "\n")))
	sha := "mirror:" + hex.EncodeToString(sum[:])
	if _, err := tx.Exec(`INSERT INTO files (sha, name, parser_id, ingested_at) VALUES (?, 'Mirrored rows', 'mirror', ?)`,
		sha, formatInstant(at)); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO statements (file_sha, account_id, id_method, from_date, to_date, opening, closing, problems, accept_note)
		VALUES (?, ?, 'manual', ?, ?, NULL, NULL, '[]', '')`, sha, accountID, from, to)
	if err != nil {
		return 0, err
	}
	stID, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	for pos, s := range srcs {
		res, err := tx.Exec(`INSERT INTO txns (statement_id, account_id, position, date, posted, amount, description,
			source_id, foreign_amount, foreign_currency, rate, category, labels)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, 0, '', '', ?, '[]')`,
			stID, accountID, pos, s.date, s.posted, -s.amount, s.desc, "mirror/"+strconv.FormatInt(s.id, 10), TransferCategory)
		if err != nil {
			return 0, err
		}
		gen, err := res.LastInsertId()
		if err != nil {
			return 0, err
		}
		out, in := s.id, gen
		if s.amount > 0 {
			out, in = gen, s.id
		}
		if err := insertPair(tx, out, in, ByMirror, at); err != nil {
			return 0, err
		}
		if err := setTransfer(tx, s.id); err != nil {
			return 0, err
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(srcs), nil
}

// ReplaceMirror undoes the ByMirror pair mirrorPairID and stores p in its place, in one SQL transaction:
// the generated row is deleted (with its statement and file once empty), a mirror_refusals row is added,
// then p is checked and stored as AddPairs would (How ByUser). One side of p must be that pair's source row.
// Refused, writing nothing, when the pair isn't an unrefused ByMirror pair or its generated row is exported.
// A side of p categorized other than TransferCategory is refused too.
func (l *Ledger) ReplaceMirror(mirrorPairID int64, p NewPair, rule *PairRule, at time.Time) error {
	if mirrorPairID == 0 {
		return errors.New("pair id is zero")
	}
	if p.How != ByUser {
		return fmt.Errorf("a pair that replaces a mirror is made by the user, not %q", p.How)
	}
	tx, err := l.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var m Pair
	err = tx.QueryRow(`SELECT out_id, in_id, how, refused FROM pairs WHERE id=?`, mirrorPairID).Scan(&m.OutID, &m.InID, &m.How, &m.Refused)
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("pair %d does not exist", mirrorPairID)
	}
	if err != nil {
		return err
	}
	if m.How != ByMirror || m.Refused {
		return fmt.Errorf("pair %d is not a mirror", mirrorPairID)
	}
	gen, err := loadRow(tx, m.InID)
	if err != nil {
		return err
	}
	srcID := m.OutID
	if gen.kind != statement.Mirrored {
		if gen, err = loadRow(tx, m.OutID); err != nil {
			return err
		}
		srcID = m.InID
	}
	if gen.exported {
		return fmt.Errorf("the mirrored row in wallet %q is already in Spendee, so it can't be replaced", gen.wallet)
	}
	if p.OutID != srcID && p.InID != srcID {
		return fmt.Errorf("pair %d/%d doesn't include transaction %d, the mirrored row's source", p.OutID, p.InID, srcID)
	}
	if _, err := tx.Exec(`DELETE FROM pairs WHERE id=?`, mirrorPairID); err != nil {
		return err
	}
	if err := deleteGenerated(tx, gen.id); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO mirror_refusals (txn_id, account_id) VALUES (?, ?)`, srcID, gen.account); err != nil {
		return err
	}
	for _, id := range []int64{p.OutID, p.InID} {
		r, err := loadRow(tx, id)
		if err != nil {
			return err
		}
		if r.cat != "" && r.cat != TransferCategory {
			return fmt.Errorf("transaction %d is categorized %q", id, r.cat)
		}
	}
	if err := storePair(tx, p, rule, at); err != nil {
		return err
	}
	return tx.Commit()
}

// deleteGenerated deletes generated row id, then its statement and file once
// they hold nothing.
func deleteGenerated(tx *sql.Tx, id int64) error {
	var stID int64
	var sha string
	if err := tx.QueryRow(`SELECT t.statement_id, s.file_sha FROM txns t JOIN statements s ON s.id = t.statement_id WHERE t.id=?`,
		id).Scan(&stID, &sha); err != nil {
		return err
	}
	for _, q := range []struct {
		sql string
		arg any
	}{
		{`DELETE FROM txns WHERE id=?`, id},
		{`DELETE FROM statements WHERE id=? AND id NOT IN (SELECT statement_id FROM txns)`, stID},
		{`DELETE FROM files WHERE sha=? AND sha NOT IN (SELECT file_sha FROM statements)`, sha},
	} {
		if _, err := tx.Exec(q.sql, q.arg); err != nil {
			return err
		}
	}
	return nil
}

// MirrorRefusals returns every mirror the user undid, by transaction and account.
func (l *Ledger) MirrorRefusals() ([]MirrorRefusal, error) {
	rows, err := l.db.Query(`SELECT txn_id, account_id FROM mirror_refusals ORDER BY txn_id, account_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MirrorRefusal
	for rows.Next() {
		var r MirrorRefusal
		if err := rows.Scan(&r.TxnID, &r.AccountID); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
