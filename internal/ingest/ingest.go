// Package ingest turns a dropped file into a preview (detected parser, matched
// account, reconciliation problems) that the user can correct, and then
// commits the whole file to the ledger at once.
package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/ledger"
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
	// NeedsPeriod means the parser gave no period, so the user must set
	// St.From and St.To, and the stored IDMethod is "manual".
	NeedsPeriod bool `json:"needsPeriod"`
}

// Preview is what Prepare found in one file.
type Preview struct {
	SHA, Name, ParserID string
	Duplicate           *ledger.FileRecord // already ingested under this content
	Unsupported         string             // no parser; carries the Reject hint if any
	Err                 string             // parser or ledger failed
	Statements          []Planned
}

// Prepare detects f's format, parses it, matches each statement to the
// ledger's accounts and checks it. It writes nothing.
func Prepare(reg *statement.Registry, led *ledger.Ledger, f statement.File) Preview {
	sum := sha256.Sum256(f.Data)
	p := Preview{SHA: hex.EncodeToString(sum[:]), Name: f.Name}

	if rec, ok, err := led.FileBySHA(p.SHA); err != nil {
		p.Err = err.Error()
		return p
	} else if ok {
		p.Duplicate = &rec
		return p
	}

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
	accounts, err := led.Accounts()
	if err != nil {
		p.Err = err.Error()
		return p
	}
	for _, st := range sts {
		cands, auto := match(accounts, parser.ID, st)
		pl := Planned{
			St:          st,
			AccountID:   auto,
			Candidates:  cands,
			Problems:    reconcile.Check(st, parser.Proof),
			NeedsPeriod: st.From.IsZero() || st.To.IsZero(),
		}
		if auto != "" {
			if pl.Refused, err = refusal(led, auto, st); err != nil {
				p.Err = err.Error()
				return p
			}
		}
		p.Statements = append(p.Statements, pl)
	}
	return p
}

// match returns the IDs of the accounts st fits, and the one it identifies by
// itself ("" when the user must pick). An account fits when it takes the
// parser's format and st's currency, and st's identifier ends with the
// account's Match; an empty identifier or an empty Match fits every such
// account. The automatic match is the single account whose non-empty Match
// the identifier ends with, so an account with no Match is never guessed.
func match(accounts []ledger.Account, parserID string, st statement.Statement) (ids []string, auto string) {
	matched := 0
	for _, a := range accounts {
		if !slices.Contains(a.Formats, parserID) || a.Currency != st.Currency {
			continue
		}
		suffix := st.Account != "" && a.Match != "" && strings.HasSuffix(st.Account, a.Match)
		if st.Account == "" || a.Match == "" || suffix {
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

// refusal says why st can't go into the account: once the account has been
// exported, its first export's opening balance already includes everything
// before it, so new rows dated earlier would be counted twice. It returns ""
// when st is fine.
func refusal(led *ledger.Ledger, accountID string, st statement.Statement) (string, error) {
	first, exported, err := led.FirstExportedDate(accountID)
	if err != nil || !exported {
		return "", err
	}
	stored, err := led.Txns(accountID)
	if err != nil {
		return "", err
	}
	known := map[string]bool{}
	for _, x := range stored {
		if x.SourceID != "" {
			known[x.SourceID] = true
		}
	}
	firstDay := first.Format(time.DateOnly)
	n := 0
	for _, x := range st.Txns {
		if (x.SourceID == "" || !known[x.SourceID]) && x.Date.Format(time.DateOnly) < firstDay {
			n++
		}
	}
	if n == 0 {
		return "", nil
	}
	return fmt.Sprintf("%d new rows are dated before %s, this account's first exported row. "+
		"The balance exported then already includes them, so adding them now would count them twice.", n, firstDay), nil
}

// Commit stores the whole previewed file, or nothing. It refuses a duplicate,
// a file that couldn't be read, and any statement without an account, without
// a period, or refused for the account chosen now. The registry gives the
// parser's proof, so each statement's problems are found again rather than
// taken from the Preview.
func Commit(reg *statement.Registry, led *ledger.Ledger, p Preview, now time.Time) (ledger.IngestResult, error) {
	switch {
	case p.Duplicate != nil:
		return ledger.IngestResult{}, fmt.Errorf("file %q is already ingested, as %q", p.Name, p.Duplicate.Name)
	case p.Unsupported != "":
		return ledger.IngestResult{}, fmt.Errorf("file %q: %s", p.Name, p.Unsupported)
	case p.Err != "":
		return ledger.IngestResult{}, fmt.Errorf("file %q: %s", p.Name, p.Err)
	}
	recs, err := records(reg, led, p)
	if err != nil {
		return ledger.IngestResult{}, fmt.Errorf("file %q: %w", p.Name, err)
	}
	return led.Ingest(ledger.FileRecord{SHA: p.SHA, Name: p.Name, ParserID: p.ParserID, IngestedAt: now}, recs)
}

// records checks each planned statement and turns it into a ledger record.
// The candidates, the refusal and the problems are worked out again now,
// since the Preview may have been edited or gone stale since Prepare. The
// Preview's own Refused and Problems are ignored.
func records(reg *statement.Registry, led *ledger.Ledger, p Preview) ([]ledger.StatementRecord, error) {
	parser, ok := reg.ByID(p.ParserID)
	if !ok {
		return nil, fmt.Errorf("unknown parser %q", p.ParserID)
	}
	accounts, err := led.Accounts()
	if err != nil {
		return nil, err
	}
	var recs []ledger.StatementRecord
	for i, pl := range p.Statements {
		cands, auto := match(accounts, p.ParserID, pl.St)
		switch {
		case pl.AccountID == "":
			return nil, fmt.Errorf("statement %d has no account; pick one", i+1)
		case !slices.Contains(cands, pl.AccountID):
			return nil, fmt.Errorf("statement %d doesn't fit account %q", i+1, pl.AccountID)
		case pl.St.From.IsZero() || pl.St.To.IsZero():
			return nil, fmt.Errorf("statement %d has no period; set its dates", i+1)
		}
		refused, err := refusal(led, pl.AccountID, pl.St)
		if err != nil {
			return nil, fmt.Errorf("statement %d: %w", i+1, err)
		}
		if refused != "" {
			return nil, fmt.Errorf("statement %d: %s", i+1, refused)
		}
		method := pl.St.IDMethod
		if method == "" || pl.NeedsPeriod || pl.AccountID != auto {
			method = "manual"
		}
		recs = append(recs, ledger.StatementRecord{AccountID: pl.AccountID, IDMethod: method, St: pl.St,
			Problems: reconcile.Check(pl.St, parser.Proof)})
	}
	return recs, nil
}
