// Package ingest turns a dropped file into a preview the user can correct,
// then commits the whole file to the ledger at once.
package ingest

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/reconcile"
	"finex/internal/statement"
)

// Planned is one parsed statement waiting to be committed. The user may edit
// AccountID, St.From and St.To before Commit.
type Planned struct {
	St         statement.Statement
	AccountID  string   // "" until matched or picked
	Candidates []string // account IDs that fit; the user picks when len != 1
	Problems   []string // from reconcile.Check
	Refused    string   // non-empty: this statement can't be committed
	Known      int      // rows the ledger would count as already known for AccountID; 0 with no account
	// NeedsPeriod means the parser gave no period, so the user must set
	// St.From and St.To, and the stored IDMethod is "manual".
	NeedsPeriod bool `json:"needsPeriod"`
}

// Preview is what Prepare found in one file.
type Preview struct {
	SHA, Name, ParserID string
	Source              ledger.FileSource  // stored with the file by Commit; the caller sets it
	Duplicate           *ledger.FileRecord // already ingested under this content
	Unsupported         string             // no parser; carries the Reject hint if any
	Err                 string             // parser or ledger failed
	Statements          []Planned
}

// Prepare detects f's format, parses it, matches each statement to the
// ledger's accounts and checks it. It writes nothing.
func Prepare(reg *statement.Registry, led *ledger.Ledger, f statement.File) Preview {
	return Check(reg, led, Parse(reg, f))
}

// Parse detects f's format and parses it, without the ledger. It is the slow
// step, since it may run pdftotext, so it can run while the ledger is in use.
// Check finishes the preview.
func Parse(reg *statement.Registry, f statement.File) Preview {
	p := Preview{SHA: ledger.FileSHA(f.Data), Name: f.Name}
	parser, _, err := reg.Detect(f)
	var unsupported *statement.UnsupportedError
	if errors.As(err, &unsupported) {
		p.Unsupported = unsupported.Error()
		return p
	}
	if err != nil {
		p.Err = err.Error()
		return p
	}
	p.ParserID = parser.ID

	sts, err := parser.Parse(f)
	if err != nil {
		p.Err = err.Error()
		return p
	}
	for i, st := range sts {
		if st.Kind == "" {
			// Every parser sets Kind; an empty one would fit no account.
			p.Err = fmt.Sprintf("parser %q gave statement %d no account kind", parser.ID, i+1)
			return p
		}
		p.Statements = append(p.Statements, Planned{St: st, NeedsPeriod: st.From.IsZero() || st.To.IsZero()})
	}
	return p
}

// Check finishes a preview from Parse against the ledger: a file already
// ingested becomes a duplicate, and each statement is matched to the
// accounts and checked. It writes nothing.
func Check(reg *statement.Registry, led *ledger.Ledger, p Preview) Preview {
	if rec, ok, err := led.FileBySHA(p.SHA); err != nil {
		return Preview{SHA: p.SHA, Name: p.Name, Source: p.Source, Err: err.Error()}
	} else if ok {
		return Preview{SHA: p.SHA, Name: p.Name, Source: p.Source, Duplicate: &rec}
	}
	return Rematch(reg, led, p, nil)
}

// match returns the IDs of the accounts st fits, and the one it identifies by
// itself ("" when the user must pick). An account fits when it takes the
// parser's format, st's currency and st's kind (an empty kind fits none), and st's
// identifier ends with any item of its Match, ignoring case; an empty
// identifier or Match fits every such account. Only a single account fitting
// by suffix is matched automatically, so an account with no Match is never
// guessed.
func match(accounts []ledger.Account, parserID string, st statement.Statement) (ids []string, auto string) {
	matched := 0
	id := strings.ToLower(st.Account)
	for _, a := range accounts {
		if !slices.Contains(a.Formats, parserID) || a.Currency != st.Currency ||
			st.Kind == "" || st.Kind != a.Kind {
			continue
		}
		items := ledger.MatchItems(a.Match)
		suffix := id != "" && slices.ContainsFunc(items, func(m string) bool { return strings.HasSuffix(id, strings.ToLower(m)) })
		if id == "" || len(items) == 0 || suffix {
			ids = append(ids, a.ID)
		}
		if suffix {
			matched++
			auto = a.ID
		}
	}
	if matched != 1 {
		auto = ""
	}
	return ids, auto
}

// mirrored returns why accountID can't take a statement when it is a
// mirrored wallet, whose rows are only generated from tracked rows; else "".
func mirrored(accounts []ledger.Account, accountID string) string {
	i := slices.IndexFunc(accounts, func(a ledger.Account) bool { return a.ID == accountID })
	if i < 0 || accounts[i].Kind != statement.Mirrored {
		return ""
	}
	return fmt.Sprintf("wallet %q is mirrored: it has no statements", accounts[i].Wallet)
}

// refusal says why st, read by parserID, can't go into the account, or ""
// when it can. It checks for the statement already imported from another file,
// then for a statement of another format over the same days, then for rows
// already imported from another file, then for rows inside the account's first
// exported opening balance.
func refusal(reg *statement.Registry, led *ledger.Ledger, accountID, parserID string, st statement.Statement) (string, error) {
	if msg, err := samePeriod(led, accountID, st); msg != "" || err != nil {
		return msg, err
	}
	if msg, err := otherFormat(reg, led, accountID, parserID, st); msg != "" || err != nil {
		return msg, err
	}
	if msg, err := reimported(led, accountID, st); msg != "" || err != nil {
		return msg, err
	}
	return beforeFirstExport(led, accountID, st)
}

// row is a stored or parsed row as the re-import checks compare it.
type row struct {
	date        string
	amount      money.Minor
	description string
}

// rowOf is the row key of one row.
func rowOf(date time.Time, amount money.Minor, description string) row {
	return row{day(date), amount, description}
}

// bySourceID maps the SourceID of each stored row that has one to the row.
func bySourceID(txns []ledger.Txn) map[string]row {
	known := map[string]row{}
	for _, x := range txns {
		if x.SourceID != "" {
			known[x.SourceID] = rowOf(x.Date, x.Amount, x.Description)
		}
	}
	return known
}

// knownRows counts the rows of st that ledger.Ingest would count as
// AlreadyKnown: the account stores their SourceID with the same details.
func knownRows(led *ledger.Ledger, accountID string, st statement.Statement) (int, error) {
	txns, err := led.Txns(accountID)
	if err != nil {
		return 0, err
	}
	known, n := bySourceID(txns), 0
	for _, x := range st.Txns {
		if k, ok := known[x.SourceID]; ok && k == rowOf(x.Date, x.Amount, x.Description) {
			n++
		}
	}
	return n, nil
}

// day is t's date as YYYY-MM-DD, which sorts by date.
func day(t time.Time) string { return t.Format(time.DateOnly) }

// overlaps reports whether the periods share a day. Both ends count, and the
// time of day doesn't.
func overlaps(from, to, otherFrom, otherTo time.Time) bool {
	return day(from) <= day(otherTo) && day(otherFrom) <= day(to)
}

// samePeriod catches a statement downloaded again as a file with other bytes.
// It refuses st when a stored statement of the account has the same From and
// To and every row of st is already stored: the account has its SourceID with the
// same date, amount and description, or, without one, a row of such a
// statement has those details (each stored row answers for one parsed row). A
// SourceID stored with other details is left for Commit's ErrConflict, which
// names the difference. A st with no rows is refused too: the period is
// already stored and st adds nothing to it. Storing it would add a second
// statement for the period with no rows of its own, so its balances would no
// longer chain. Only an exact period counts: a statement whose period differs
// is a real one, even when its late-posted rows were also in the one before.
func samePeriod(led *ledger.Ledger, accountID string, st statement.Statement) (string, error) {
	stored, err := led.Statements(accountID)
	if err != nil {
		return "", err
	}
	same := map[int64]bool{} // the statements with st's period
	first := ""              // the SHA of the first one's file
	for _, s := range stored {
		if day(s.From) == day(st.From) && day(s.To) == day(st.To) {
			same[s.ID] = true
			if first == "" {
				first = s.FileSHA
			}
		}
	}
	if len(same) == 0 {
		return "", nil
	}
	txns, err := led.Txns(accountID)
	if err != nil {
		return "", err
	}
	known := bySourceID(txns)
	idless := map[row]int{}
	for _, x := range txns {
		if x.SourceID == "" && same[x.StatementID] {
			idless[rowOf(x.Date, x.Amount, x.Description)]++
		}
	}
	for _, x := range st.Txns {
		k := rowOf(x.Date, x.Amount, x.Description)
		if x.SourceID != "" {
			if known[x.SourceID] != k {
				return "", nil
			}
			continue
		}
		if idless[k] == 0 {
			return "", nil
		}
		idless[k]--
	}
	earlier, _, err := led.FileBySHA(first)
	if err != nil {
		return "", err
	}
	why := "every row is already stored"
	if len(st.Txns) == 0 {
		why = "this file has no rows"
	}
	return fmt.Sprintf("this statement is already imported as %q: same period, and %s", earlier.Name, why), nil
}

// otherFormat refuses st when the account stores a statement of another format
// whose period shares a day with it. Two formats of one account list the same
// transactions with other ids and descriptions, so no other check sees them.
func otherFormat(reg *statement.Registry, led *ledger.Ledger, accountID, parserID string, st statement.Statement) (string, error) {
	stored, err := led.Statements(accountID)
	if err != nil {
		return "", err
	}
	for _, s := range stored {
		if !overlaps(s.From, s.To, st.From, st.To) {
			continue
		}
		earlier, _, err := led.FileBySHA(s.FileSHA)
		if err != nil {
			return "", err
		}
		if earlier.ParserID == parserID {
			continue
		}
		format := earlier.ParserID // a format finex no longer reads
		if p, ok := reg.ByID(earlier.ParserID); ok {
			format = fmt.Sprintf("%s %s %s", p.Institution, st.Kind, p.Format)
		}
		return fmt.Sprintf("its dates overlap %q, which is another format (%s). Adding both would count the same transactions twice. "+
			"Remove that file first, or leave this one out.", earlier.Name, format), nil
	}
	return "", nil
}

// reimported catches a statement downloaded again as a file with other bytes.
// It refuses st when a stored statement of the account overlaps its period and
// a row of st without a SourceID equals a row of that statement (same date,
// amount and description). SourceID dedupe can't see such rows.
func reimported(led *ledger.Ledger, accountID string, st statement.Statement) (string, error) {
	stored, err := led.Statements(accountID)
	if err != nil {
		return "", err
	}
	overlapping := map[int64]string{} // statement id -> its file's SHA
	for _, s := range stored {
		if overlaps(s.From, s.To, st.From, st.To) {
			overlapping[s.ID] = s.FileSHA
		}
	}
	if len(overlapping) == 0 {
		return "", nil
	}
	txns, err := led.Txns(accountID)
	if err != nil {
		return "", err
	}
	fileOf := map[row]string{} // stored row -> its file's SHA
	for _, x := range txns {
		if sha, ok := overlapping[x.StatementID]; ok {
			fileOf[rowOf(x.Date, x.Amount, x.Description)] = sha
		}
	}
	n, sha := 0, ""
	for _, x := range st.Txns {
		if x.SourceID != "" {
			continue
		}
		if s, ok := fileOf[rowOf(x.Date, x.Amount, x.Description)]; ok {
			n++
			sha = s
		}
	}
	if n == 0 {
		return "", nil
	}
	earlier, _, err := led.FileBySHA(sha)
	if err != nil {
		return "", err
	}
	if n == 1 {
		return fmt.Sprintf("1 row without a transaction id looks already imported from %q, whose period overlaps this one. "+
			"Adding it again would count it twice.", earlier.Name), nil
	}
	return fmt.Sprintf("%d rows without a transaction id look already imported from %q, whose period overlaps this one. "+
		"Adding them again would count them twice.", n, earlier.Name), nil
}

// beforeFirstExport refuses st when the account has been exported and st holds
// new rows posted (or, with no posting date, dated) before the first export's
// anchor: that export's opening balance already includes them. A row is new
// unless its SourceID is already stored for the account, so a row without a
// SourceID is always new.
func beforeFirstExport(led *ledger.Ledger, accountID string, st statement.Statement) (string, error) {
	anchor, exported, err := led.ExportAnchor(accountID)
	if err != nil || !exported {
		return "", err
	}
	stored, err := led.Txns(accountID)
	if err != nil {
		return "", err
	}
	known, n := bySourceID(stored), 0
	for _, x := range st.Txns {
		if _, ok := known[x.SourceID]; !ok && statement.Day(x.Date, x.Posted).Before(anchor) {
			n++
		}
	}
	if n == 0 {
		return "", nil
	}
	opened := day(anchor)
	if n == 1 {
		return fmt.Sprintf("1 new row is posted before %s, where this account's first export opened. "+
			"The balance exported then already includes it, so adding it now would count it twice.", opened), nil
	}
	return fmt.Sprintf("%d new rows are posted before %s, where this account's first export opened. "+
		"The balance exported then already includes them, so adding them now would count them twice.", n, opened), nil
}

// Rematch is Revise after giving each statement with no account the one
// account that identifies it by itself. Check uses it, and so does a pending
// file whose accounts may have changed since it was dropped. A statement that
// already has an account keeps it, and so does one whose index is in picked,
// whose account the user set, even to none.
func Rematch(reg *statement.Registry, led *ledger.Ledger, p Preview, picked []int) Preview {
	if p.Duplicate != nil || p.Unsupported != "" || p.Err != "" {
		return p
	}
	accounts, err := led.Accounts()
	if err != nil {
		p.Err = err.Error()
		return p
	}
	p.Statements = slices.Clone(p.Statements)
	for i := range p.Statements {
		if pl := &p.Statements[i]; pl.AccountID == "" && !slices.Contains(picked, i) {
			_, pl.AccountID = match(accounts, p.ParserID, pl.St)
		}
	}
	return Revise(reg, led, p)
}

// Revise returns a copy of p with each statement's Candidates, Problems,
// Refused and Known worked out again from its St and AccountID, so the page
// can show the outcome of an edit before Commit. Refused is "" while AccountID
// is empty. AccountID, St and NeedsPeriod are kept, and a Preview with
// Duplicate, Unsupported or Err set comes back unchanged. Commit still
// re-checks everything, so a stale or forged Preview can't get past it.
func Revise(reg *statement.Registry, led *ledger.Ledger, p Preview) Preview {
	if p.Duplicate != nil || p.Unsupported != "" || p.Err != "" {
		return p
	}
	parser, ok := reg.ByID(p.ParserID)
	if !ok {
		p.Err = fmt.Sprintf("unknown parser %q", p.ParserID)
		return p
	}
	accounts, err := led.Accounts()
	if err != nil {
		p.Err = err.Error()
		return p
	}
	p.Statements = slices.Clone(p.Statements)
	for i := range p.Statements {
		pl := &p.Statements[i]
		pl.Candidates, _ = match(accounts, p.ParserID, pl.St)
		pl.Problems = reconcile.Check(pl.St, parser.Proof)
		pl.Refused, pl.Known = "", 0
		if pl.AccountID != "" {
			if pl.Known, err = knownRows(led, pl.AccountID, pl.St); err != nil {
				p.Err = err.Error()
				return p
			}
		}
		mirror := mirrored(accounts, pl.AccountID)
		switch {
		case pl.AccountID == "":
		case mirror != "":
			pl.Refused = mirror
		case !slices.Contains(pl.Candidates, pl.AccountID):
			pl.Refused = fmt.Sprintf("this file doesn't fit account %q", pl.AccountID)
		default:
			if pl.Refused, err = refusal(reg, led, pl.AccountID, p.ParserID, pl.St); err != nil {
				p.Err = err.Error()
				return p
			}
		}
	}
	return p
}

// unusable returns why p has no statements to commit: it is a duplicate, or
// it couldn't be read.
func unusable(p Preview) error {
	switch {
	case p.Duplicate != nil:
		return fmt.Errorf("file %q is already ingested, as %q", p.Name, p.Duplicate.Name)
	case p.Unsupported != "":
		return fmt.Errorf("file %q: %s", p.Name, p.Unsupported)
	case p.Err != "":
		return fmt.Errorf("file %q: %s", p.Name, p.Err)
	}
	return nil
}

// Commit stores the whole previewed file, or nothing. It refuses a duplicate,
// an unreadable file, and any statement without an account or period or
// refused for the chosen account. Problems are found again with the registry's
// proof, not taken from the Preview.
func Commit(reg *statement.Registry, led *ledger.Ledger, p Preview, now time.Time) (ledger.IngestResult, error) {
	if err := unusable(p); err != nil {
		return ledger.IngestResult{}, err
	}
	recs, err := records(reg, led, p)
	if err != nil {
		return ledger.IngestResult{}, fmt.Errorf("file %q: %w", p.Name, err)
	}
	return led.Ingest(ledger.FileRecord{SHA: p.SHA, Name: p.Name, ParserID: p.ParserID, IngestedAt: now, FileSource: p.Source}, recs)
}

// records checks each planned statement and turns it into a ledger record.
// Revise works candidates, refusal and problems out again, since the Preview
// may be edited or stale; its own Refused and Problems are ignored.
func records(reg *statement.Registry, led *ledger.Ledger, p Preview) ([]ledger.StatementRecord, error) {
	p = Revise(reg, led, p)
	if p.Err != "" {
		return nil, errors.New(p.Err)
	}
	accounts, err := led.Accounts()
	if err != nil {
		return nil, err
	}
	var recs []ledger.StatementRecord
	for i, pl := range p.Statements {
		switch {
		case pl.AccountID == "":
			return nil, fmt.Errorf("statement %d has no account; pick one", i+1)
		case pl.Refused != "":
			return nil, fmt.Errorf("statement %d: %s", i+1, pl.Refused)
		case pl.St.From.IsZero() || pl.St.To.IsZero():
			return nil, fmt.Errorf("statement %d has no period; set its dates", i+1)
		}
		method := pl.St.IDMethod
		if _, auto := match(accounts, p.ParserID, pl.St); method == "" || pl.NeedsPeriod || pl.AccountID != auto {
			method = "manual"
		}
		recs = append(recs, ledger.StatementRecord{AccountID: pl.AccountID, IDMethod: method, St: pl.St, Problems: pl.Problems})
	}
	return recs, nil
}
