package ledger

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// TransferCategory is the category pairing gives both sides of a transfer.
const TransferCategory = "Transfer"

// Movable reports whether pairing may give x TransferCategory: x is
// uncategorized, already TransferCategory, or categorized by a rule. A
// category set by hand stays.
func (x Txn) Movable() bool {
	return x.Category == "" || x.Category == TransferCategory || x.RuleID != 0
}

// Exported reports whether x is in Spendee, or in a saved export the user
// hasn't confirmed yet (Held).
func (x Txn) Exported() bool { return x.BatchID != 0 || x.Held }

// BareSourceID returns id without the direction suffix ("/in" or "/out") a
// parser adds, so both sides of one transfer share it. "" stays "".
func BareSourceID(id string) string {
	return strings.TrimSuffix(strings.TrimSuffix(id, "/in"), "/out")
}

// PairWindow is how many days apart, inclusive, the two sides of a transfer
// may be, on Date or Posted.
const PairWindow = 5

// Near reports whether a and b are within PairWindow days on any of their
// dates. A zero date is skipped.
func Near(a, b Txn) bool {
	for _, x := range []time.Time{a.Date, a.Posted} {
		for _, y := range []time.Time{b.Date, b.Posted} {
			if !x.IsZero() && !y.IsZero() && x.Sub(y).Abs() <= PairWindow*24*time.Hour {
				return true
			}
		}
	}
	return false
}

// PairHow says how a pair was made.
type PairHow string

// The ways a pair is made.
const (
	ByID     PairHow = "id"     // both rows carry the same shared id, in one format, within PairWindow
	ByAmount PairHow = "amount" // the only equal-and-opposite candidate in the window
	ByUser   PairHow = "user"   // the user picked it from a question's candidates
	ByMirror PairHow = "mirror" // a row sent to a mirrored wallet and its generated row
)

// NewPair is a pair to store. How is ByID, ByAmount or ByUser.
type NewPair struct {
	OutID, InID int64
	How         PairHow
}

// Pair is a stored pair: the out side is the negative row.
type Pair struct {
	ID, OutID, InID int64
	How             PairHow
	Refused         bool // the user unpaired it; never made again
}

// PairRule remembers which wallet the user chose for rows like one.
type PairRule struct {
	ID             int64
	AccountID      string    // the row's account
	Mode           MatchMode // contains | exact
	Pattern        string    // on that row's description; trimmed, never empty
	OtherAccountID string    // the other wallet of the transfer, tracked or mirrored
}

// pairRow is what the pair checks need of one stored transaction.
type pairRow struct {
	id                   int64
	account, currency    string
	kind                 statement.Kind
	amount               money.Minor
	desc, source, cat    string
	ruled                bool   // a rule set cat
	format               string // parser ID of the row's file
	exported, paired     bool   // exported: in a batch or held
	held                 bool   // held and in no batch
	statementID          int64
	date, posted, wallet string
}

// loadRow reads transaction id with its account. An unknown id is an error.
func loadRow(tx *txn, id int64) (pairRow, error) {
	if id == 0 {
		return pairRow{}, errors.New("transaction id is zero")
	}
	r := pairRow{id: id}
	err := tx.QueryRow(`SELECT t.account_id, a.currency, a.kind, a.wallet, t.amount, t.description, t.source_id, t.category, t.rule_id IS NOT NULL,
		t.batch_id IS NOT NULL OR t.held = 1, t.batch_id IS NULL AND t.held = 1, EXISTS (SELECT 1 FROM pairs p WHERE p.refused = 0 AND (p.out_id = t.id OR p.in_id = t.id)),
		t.statement_id, t.date, t.posted, f.parser_id
		FROM txns t JOIN accounts a ON a.id = t.account_id
			JOIN statements s ON s.id = t.statement_id JOIN files f ON f.sha = s.file_sha
		WHERE t.id = ?`, id).
		Scan(&r.account, &r.currency, &r.kind, &r.wallet, &r.amount, &r.desc, &r.source, &r.cat, &r.ruled,
			&r.exported, &r.held, &r.paired, &r.statementID, &r.date, &r.posted, &r.format)
	if errors.Is(err, sql.ErrNoRows) {
		return pairRow{}, fmt.Errorf("transaction %d does not exist", id)
	}
	return r, err
}

// dates returns r's Date and Posted as a Txn, for Near.
func (r pairRow) dates() (Txn, error) {
	d, err := parseDate(r.date)
	if err != nil {
		return Txn{}, err
	}
	p, err := parseDate(r.posted)
	return Txn{Date: d, Posted: p}, err
}

// checkPair refuses a pair that breaks an invariant of AddPairs.
func checkPair(tx *txn, p NewPair, out, in pairRow) error {
	if out.amount >= 0 || in.amount <= 0 {
		return fmt.Errorf("pair %d/%d: the out side must be negative and the in side positive", p.OutID, p.InID)
	}
	if out.account == in.account {
		return fmt.Errorf("pair %d/%d: both rows are in account %q", p.OutID, p.InID, out.account)
	}
	if out.kind == statement.Mirrored || in.kind == statement.Mirrored {
		return fmt.Errorf("pair %d/%d: a mirrored wallet's row pairs only through its mirror", p.OutID, p.InID)
	}
	switch p.How {
	case ByAmount, ByUser:
		if out.currency != in.currency || in.amount != -out.amount {
			return fmt.Errorf("pair %d/%d: the amounts are not equal and opposite in one currency", p.OutID, p.InID)
		}
	case ByID:
		if b := BareSourceID(out.source); b == "" || b != BareSourceID(in.source) || out.format != in.format {
			return fmt.Errorf("pair %d/%d: the rows don't share a transaction id in one format", p.OutID, p.InID)
		}
		o, err := out.dates()
		if err != nil {
			return err
		}
		i, err := in.dates()
		if err != nil {
			return err
		}
		if !Near(o, i) {
			return fmt.Errorf("pair %d/%d: the rows are more than %d days apart", p.OutID, p.InID, PairWindow)
		}
	default:
		return fmt.Errorf("pair %d/%d: how %q is not id, amount or user", p.OutID, p.InID, p.How)
	}
	if out.paired || in.paired {
		return fmt.Errorf("pair %d/%d: a row is already paired", p.OutID, p.InID)
	}
	if out.exported && in.exported {
		return fmt.Errorf("pair %d/%d: both rows are already in Spendee", p.OutID, p.InID)
	}
	refused, err := exists(tx, `SELECT 1 FROM pairs WHERE out_id=? AND in_id=? AND refused=1`, p.OutID, p.InID)
	if err != nil {
		return err
	}
	if refused {
		return fmt.Errorf("pair %d/%d was unpaired before", p.OutID, p.InID)
	}
	return nil
}

// AddPairs stores ps and, when rule is non-nil, the rule, in one SQL
// transaction. A rule needs exactly one pair, and its AccountID names the
// side it was made from. Each side that is unexported, and uncategorized or
// categorized by a rule, gets TransferCategory, which joins the category list if missing. Any refusal
// writes nothing.
func (l *Ledger) AddPairs(ps []NewPair, rule *PairRule, at time.Time) error {
	if len(ps) == 0 {
		return errors.New("no pairs given")
	}
	if rule != nil && len(ps) != 1 {
		return errors.New("a pair rule goes with exactly one pair")
	}
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	seen := map[int64]bool{}
	for _, p := range ps {
		for _, id := range []int64{p.OutID, p.InID} {
			if seen[id] {
				return fmt.Errorf("transaction %d is listed more than once", id)
			}
			seen[id] = true
		}
		if err := storePair(tx, p, rule, at); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// storePair checks p and stores it with rule (when non-nil), giving each
// side setTransfer accepts TransferCategory.
func storePair(tx *txn, p NewPair, rule *PairRule, at time.Time) error {
	out, err := loadRow(tx, p.OutID)
	if err != nil {
		return err
	}
	in, err := loadRow(tx, p.InID)
	if err != nil {
		return err
	}
	if err := checkPair(tx, p, out, in); err != nil {
		return err
	}
	if rule != nil {
		src, other := out, in
		if in.account == rule.AccountID {
			src, other = in, out
		}
		r, err := checkRule(tx, *rule, src, other.account)
		if err != nil {
			return err
		}
		if err := insertRule(tx, r); err != nil {
			return err
		}
	}
	if err := insertPair(tx, p.OutID, p.InID, p.How, at); err != nil {
		return err
	}
	return setTransfer(tx, p.OutID, p.InID)
}

func insertPair(tx *txn, out, in int64, how PairHow, at time.Time) error {
	_, err := tx.Exec(`INSERT INTO pairs (out_id, in_id, how, made_at) VALUES (?, ?, ?, ?)`, out, in, how, formatInstant(at))
	return err
}

// unexported is the SQL condition for a txns row that is in no batch and not
// held, so its category can still change.
const unexported = "batch_id IS NULL AND held = 0"

// paired is the SQL condition for a txns row that is a side of a live pair.
// The table must be unaliased.
const paired = "EXISTS (SELECT 1 FROM pairs p WHERE p.refused = 0 AND txns.id IN (p.out_id, p.in_id))"

// movable is Txn.Movable for a pairRow.
func (r pairRow) movable() bool { return r.cat == "" || r.cat == TransferCategory || r.ruled }

// setTransfer gives each listed row that is unexported, not held, and movable
// (Txn.Movable), TransferCategory with no rule, and adds TransferCategory to
// the category list when missing.
func setTransfer(tx *txn, ids ...int64) error {
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE txns SET category=?, rule_id=NULL WHERE id=? AND (category='' OR rule_id IS NOT NULL) AND `+unexported,
			TransferCategory, id); err != nil {
			return err
		}
	}
	return addCategories(tx, TransferCategory)
}

// clearTransfer blanks TransferCategory on each listed row that is unexported
// and not held.
func clearTransfer(tx *txn, ids ...int64) error {
	for _, id := range ids {
		if _, err := tx.Exec(`UPDATE txns SET category='', rule_id=NULL WHERE id=? AND category=? AND `+unexported, id, TransferCategory); err != nil {
			return err
		}
	}
	return nil
}

// checkRule returns r trimmed, or an error when it doesn't fit src, the row
// it was made from, and otherAccount, the wallet the user chose for it.
func checkRule(tx *txn, r PairRule, src pairRow, otherAccount string) (PairRule, error) {
	r.Pattern = strings.TrimSpace(r.Pattern)
	if r.Pattern == "" {
		return r, errors.New("pair rule Pattern is empty")
	}
	if !r.Mode.Valid() {
		return r, fmt.Errorf("pair rule Mode %q is not supported", r.Mode)
	}
	if r.AccountID == "" || r.OtherAccountID == "" {
		return r, errors.New("pair rule account is empty")
	}
	if r.AccountID == r.OtherAccountID {
		return r, errors.New("pair rule names one account on both sides")
	}
	for _, id := range []string{r.AccountID, r.OtherAccountID} {
		ok, err := exists(tx, `SELECT 1 FROM accounts WHERE id=?`, id)
		if err != nil {
			return r, err
		}
		if !ok {
			return r, fmt.Errorf("pair rule account %q does not exist", id)
		}
	}
	if r.AccountID != src.account {
		return r, fmt.Errorf("pair rule account %q is not the account of transaction %d", r.AccountID, src.id)
	}
	if !r.Mode.Matches(r.Pattern, src.desc) {
		return r, fmt.Errorf("pair rule pattern %q doesn't match transaction %d", r.Pattern, src.id)
	}
	if r.OtherAccountID != otherAccount {
		return r, fmt.Errorf("pair rule other account %q is not the other side of the transfer", r.OtherAccountID)
	}
	return r, nil
}

// insertRule stores r, refusing one already stored.
func insertRule(tx *txn, r PairRule) error {
	dup, err := exists(tx, `SELECT 1 FROM pair_rules WHERE account_id=? AND mode=? AND pattern=? AND other_account_id=?`,
		r.AccountID, r.Mode, r.Pattern, r.OtherAccountID)
	if err != nil {
		return err
	}
	if dup {
		return fmt.Errorf("pair rule %q is already stored", r.Pattern)
	}
	_, err = tx.Exec(`INSERT INTO pair_rules (account_id, mode, pattern, other_account_id) VALUES (?, ?, ?, ?)`,
		r.AccountID, r.Mode, r.Pattern, r.OtherAccountID)
	return err
}

// Pairs returns every pair, paired and refused, by ID.
func (l *Ledger) Pairs() ([]Pair, error) {
	return queryAll(l.q(), `SELECT `+pairCols+` FROM pairs ORDER BY id`, scanPair)
}

const pairCols = `id, out_id, in_id, how, refused`

func scanPair(s scanner) (Pair, error) {
	var p Pair
	err := s.Scan(&p.ID, &p.OutID, &p.InID, &p.How, &p.Refused)
	return p, err
}

// loadPair reads pair id. A zero or unknown id is an error.
func loadPair(tx *txn, id int64) (Pair, error) {
	if id == 0 {
		return Pair{}, errors.New("pair id is zero")
	}
	p, err := scanPair(tx.QueryRow(`SELECT `+pairCols+` FROM pairs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return Pair{}, fmt.Errorf("pair %d does not exist", id)
	}
	return p, err
}

// PairPartners maps each of the account's paired transaction IDs to the
// account of the other side. Refused pairs are left out.
func (l *Ledger) PairPartners(accountID string) (map[int64]string, error) {
	if accountID == "" {
		return nil, errors.New("account ID is empty")
	}
	return queryMap(l.q(), `
		SELECT o.id, i.account_id FROM pairs p JOIN txns o ON o.id = p.out_id JOIN txns i ON i.id = p.in_id
			WHERE p.refused = 0 AND o.account_id = ?
		UNION ALL
		SELECT i.id, o.account_id FROM pairs p JOIN txns o ON o.id = p.out_id JOIN txns i ON i.id = p.in_id
			WHERE p.refused = 0 AND i.account_id = ?`,
		func(r scanner) (id int64, other string, err error) { err = r.Scan(&id, &other); return id, other, err },
		accountID, accountID)
}

// loadPairRows reads pair id with its out and in rows.
func loadPairRows(tx *txn, id int64) (p Pair, out, in pairRow, err error) {
	if p, err = loadPair(tx, id); err != nil {
		return
	}
	if out, err = loadRow(tx, p.OutID); err != nil {
		return
	}
	in, err = loadRow(tx, p.InID)
	return
}

// mirrorSides splits a mirror pair's rows into the generated row, which is in
// the mirrored account, and the source row it was made from.
func mirrorSides(out, in pairRow) (gen, src pairRow) {
	if in.kind == statement.Mirrored {
		return in, out
	}
	return out, in
}

// unpairRefusal is the sentence that says why pair p, with its rows, can't be
// unpaired, or "" when it can. Unpair and UnpairRefusal both use it.
func unpairRefusal(p Pair, out, in pairRow) string {
	switch {
	case p.Refused:
		return fmt.Sprintf("pair %d is already unpaired", p.ID)
	case out.exported && in.exported:
		return fmt.Sprintf("both rows of pair %d are %s, so it can't be unpaired", p.ID, whereExported(out, in))
	case p.How == ByMirror:
		if gen, _ := mirrorSides(out, in); gen.exported {
			return fmt.Sprintf("the mirrored row in wallet %q is %s, so this transfer can't be unpaired", gen.wallet, whereExported(gen))
		}
	}
	return ""
}

// whereExported says where the exported rows are: "already in Spendee", "in
// a saved export" when every one is only held, or both when they differ.
func whereExported(rows ...pairRow) string {
	held := 0
	for _, r := range rows {
		if r.held {
			held++
		}
	}
	switch held {
	case 0:
		return "already in Spendee"
	case len(rows):
		return "in a saved export"
	}
	return "in Spendee or a saved export"
}

// UnpairRefusal returns why Unpair would refuse pair id, or "" when it would
// go ahead. A zero or unknown id is an error.
func (l *Ledger) UnpairRefusal(id int64) (string, error) {
	tx, err := l.begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	p, out, in, err := loadPairRows(tx, id)
	if err != nil {
		return "", err
	}
	return unpairRefusal(p, out, in), nil
}

// Unpair undoes pair id, in one SQL transaction. A mirror pair loses its
// generated row, and the mirror is recorded in mirror_refusals; any other pair
// is kept as refused. TransferCategory is blanked on each unexported side.
// An unknown or refused pair, one exported on both sides, and a mirror whose
// generated row is exported are refused.
func (l *Ledger) Unpair(id int64) error {
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, out, in, err := loadPairRows(tx, id)
	if err != nil {
		return err
	}
	if msg := unpairRefusal(p, out, in); msg != "" {
		return errors.New(msg)
	}
	if p.How != ByMirror {
		if _, err := tx.Exec(`UPDATE pairs SET refused=1 WHERE id=?`, id); err != nil {
			return err
		}
		if err := clearTransfer(tx, p.OutID, p.InID); err != nil {
			return err
		}
		return tx.Commit()
	}
	gen, src := mirrorSides(out, in)
	if err := unmirror(tx, id, gen, src.id); err != nil {
		return err
	}
	if err := clearTransfer(tx, src.id); err != nil {
		return err
	}
	return tx.Commit()
}

// PairRules returns every pair rule by ID, oldest first.
func (l *Ledger) PairRules() ([]PairRule, error) {
	return queryAll(l.q(), `SELECT id, account_id, mode, pattern, other_account_id FROM pair_rules ORDER BY id`,
		func(s scanner) (r PairRule, err error) {
			err = s.Scan(&r.ID, &r.AccountID, &r.Mode, &r.Pattern, &r.OtherAccountID)
			return r, err
		})
}

// RemovePairRule deletes a pair rule. A zero or unknown id is an error.
func (l *Ledger) RemovePairRule(id int64) error {
	if id == 0 {
		return errors.New("pair rule id is zero")
	}
	res, err := l.q().Exec(`DELETE FROM pair_rules WHERE id=?`, id)
	if err != nil {
		return err
	}
	return mustAffect(res, fmt.Sprintf("pair rule %d does not exist", id))
}

// DropAutoPairs deletes the listed ByAmount pairs without refusing them, in
// one SQL transaction, so pairing can ask about them again: a rival row has
// arrived. TransferCategory is blanked on both sides. A zero or unknown id, a
// pair that isn't a live ByAmount pair, and one with an exported or held side
// are refused, and nothing is written.
func (l *Ledger) DropAutoPairs(ids []int64) error {
	if len(ids) == 0 {
		return errors.New("no pairs given")
	}
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range ids {
		p, err := loadPair(tx, id)
		if err != nil {
			return err
		}
		if p.How != ByAmount || p.Refused {
			return fmt.Errorf("pair %d is not an automatic amount pair", id)
		}
		exported, err := exists(tx, `SELECT 1 FROM txns WHERE id IN (?, ?) AND (batch_id IS NOT NULL OR held = 1)`, p.OutID, p.InID)
		if err != nil {
			return err
		}
		if exported {
			return fmt.Errorf("a row of pair %d is already in Spendee", id)
		}
		if _, err := tx.Exec(`DELETE FROM pairs WHERE id=?`, id); err != nil {
			return err
		}
		if err := clearTransfer(tx, p.OutID, p.InID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Refuse records, in one SQL transaction, pairs the user said are not a
// transfer (stored as refused, so never made) and mirrors the user declined.
// Each pair's How is ignored. A zero id, an empty account and an unknown row
// or account are refused, and nothing is written.
func (l *Ledger) Refuse(ps []NewPair, mirrors []MirrorRefusal, at time.Time) error {
	if len(ps)+len(mirrors) == 0 {
		return errors.New("nothing to refuse")
	}
	tx, err := l.begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, p := range ps {
		for _, id := range []int64{p.OutID, p.InID} {
			if _, err := loadRow(tx, id); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT INTO pairs (out_id, in_id, how, refused, made_at) VALUES (?, ?, ?, 1, ?)`,
			p.OutID, p.InID, ByUser, formatInstant(at)); err != nil {
			return err
		}
	}
	for _, m := range mirrors {
		if m.AccountID == "" {
			return errors.New("account ID is empty")
		}
		if _, err := loadRow(tx, m.TxnID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO mirror_refusals (txn_id, account_id) VALUES (?, ?)`, m.TxnID, m.AccountID); err != nil {
			return err
		}
	}
	return tx.Commit()
}
