// Package rbcqbo reads RBC chequing downloads in QBO (OFX) form. A file holds
// one account over any range of dates, with a closing balance as of the
// download date and no opening balance.
package rbcqbo

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"slices"
	"strings"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

// rbcBankID is the <SONRS><INTU.BID> RBC files carry; they have no <FI>.
// Verified on one real file.
const rbcBankID = "00015"

// chequingType is the <ACCTTYPE> of a chequing account.
const chequingType = "CHECKING"

// maxAsOfGap is how many days LEDGERBAL's DTASOF may fall after DTEND.
// ponytail: a quiet week between the last row and the download; a longer gap
// looks like a past-range download, whose balance belongs to a later date.
const maxAsOfGap = 7

// Parser returns the RBC chequing QBO parser.
func Parser() statement.Parser {
	return statement.Parser{
		ID:          "rbc-chequing-qbo",
		Institution: "RBC",
		Format:      "QBO",
		Kinds:       []statement.Kind{statement.Chequing},
		Proof:       statement.ProofFinal,
		Detect:      detect,
		Parse:       parse,
	}
}

// token is one tag of an OFX file with the text that follows it.
type token struct {
	tag   string
	close bool
	value string
}

// tokenize splits OFX text on "<". "TAG>value" opens TAG with the trimmed,
// unescaped value up to the next "<"; "/TAG>" closes it. Text before the
// first tag (the SGML header) and "<?...>" or "<!...>" tags are skipped.
func tokenize(text string) ([]token, error) {
	parts := strings.Split(text, "<")
	var toks []token
	for _, part := range parts[1:] {
		name, rest, ok := strings.Cut(part, ">")
		if !ok {
			return nil, errors.New("rbcqbo: tag with no closing '>'")
		}
		if strings.HasPrefix(name, "?") || strings.HasPrefix(name, "!") {
			continue
		}
		t := token{tag: strings.TrimSpace(name), value: html.UnescapeString(strings.TrimSpace(rest))}
		if after, found := strings.CutPrefix(t.tag, "/"); found {
			t.tag, t.close, t.value = strings.TrimSpace(after), true, ""
		}
		if t.tag == "" {
			return nil, errors.New("rbcqbo: empty tag")
		}
		toks = append(toks, t)
	}
	return toks, nil
}

// document is what parse needs from an OFX file.
type document struct {
	header map[string][]string // "PARENT/TAG" -> every value seen
	stmtrs int                 // times <STMTRS> was opened
	txns   []map[string]string // leaves of each <STMTTRN>, in file order
}

// read walks the tokens. An empty-valued tag opens an aggregate when the file
// closes that tag somewhere and the very next token is not its own close;
// otherwise it is an empty leaf. This reads SGML (leaves never closed) and
// XML (every tag closed) alike.
func read(toks []token) (document, error) {
	closed := map[string]bool{}
	for _, t := range toks {
		if t.close {
			closed[t.tag] = true
		}
	}
	doc := document{header: map[string][]string{}}
	var stack []string
	var txn map[string]string
	for i, t := range toks {
		if t.close {
			// Pop to the most recent open of this tag; a close with no open
			// (a closed leaf) is ignored.
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j] == t.tag {
					stack = stack[:j]
					if t.tag == "STMTTRN" {
						doc.txns = append(doc.txns, txn)
						txn = nil
					}
					break
				}
			}
			continue
		}
		parent := ""
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		emptyLeaf := i+1 < len(toks) && toks[i+1].close && toks[i+1].tag == t.tag
		if t.value == "" && closed[t.tag] && !emptyLeaf {
			if t.tag == "STMTTRN" {
				if parent != "BANKTRANLIST" {
					return document{}, errors.New("rbcqbo: <STMTTRN> outside <BANKTRANLIST>")
				}
				txn = map[string]string{}
			}
			if t.tag == "STMTRS" {
				doc.stmtrs++
			}
			stack = append(stack, t.tag)
			continue
		}
		if parent == "STMTTRN" {
			if _, dup := txn[t.tag]; dup {
				return document{}, fmt.Errorf("rbcqbo: <%s> twice in one transaction", t.tag)
			}
			txn[t.tag] = t.value
			continue
		}
		// Rows sit only in <STMTTRN>; any other leaf here (an unclosed
		// <STMTTRN> or its fields) would lose rows.
		if parent == "BANKTRANLIST" && t.tag != "DTSTART" && t.tag != "DTEND" {
			return document{}, fmt.Errorf("rbcqbo: unexpected <%s> in <BANKTRANLIST>", t.tag)
		}
		key := parent + "/" + t.tag
		doc.header[key] = append(doc.header[key], t.value)
	}
	if txn != nil {
		return document{}, errors.New("rbcqbo: <STMTTRN> not closed")
	}
	return doc, nil
}

// one returns the single value of a header key, failing when it is missing,
// repeated or empty.
func (d document) one(key string) (string, error) {
	v := d.header[key]
	switch {
	case len(v) == 0:
		return "", fmt.Errorf("rbcqbo: <%s> not found", key)
	case len(v) > 1:
		return "", fmt.Errorf("rbcqbo: <%s> appears %d times", key, len(v))
	case v[0] == "":
		return "", fmt.Errorf("rbcqbo: <%s> is empty", key)
	}
	return v[0], nil
}

// load tokenizes and reads f, refusing data that does not start like OFX.
func load(f statement.File) (document, error) {
	data := bytes.TrimSpace(bytes.TrimPrefix(f.Data, []byte("\xef\xbb\xbf")))
	if !bytes.HasPrefix(data, []byte("OFXHEADER")) && !bytes.HasPrefix(data, []byte("<?xml")) && !bytes.HasPrefix(data, []byte("<OFX>")) {
		return document{}, errors.New("rbcqbo: not an OFX file")
	}
	toks, err := tokenize(string(data))
	if err != nil {
		return document{}, err
	}
	return read(toks)
}

func detect(f statement.File) statement.Confidence {
	doc, err := load(f)
	if err != nil {
		return statement.None
	}
	bid, err := doc.one("SONRS/INTU.BID")
	if err != nil || bid != rbcBankID || doc.stmtrs == 0 {
		return statement.None
	}
	return statement.Content
}

// parse returns one statement per file, even when the file spans years.
func parse(f statement.File) ([]statement.Statement, error) {
	doc, err := load(f)
	if err != nil {
		return nil, err
	}
	if n := doc.stmtrs; n != 1 {
		return nil, fmt.Errorf("rbcqbo: %d <STMTRS> in the file, want 1", n)
	}
	get := map[string]string{}
	for _, key := range []string{"STMTRS/CURDEF", "BANKACCTFROM/ACCTID", "BANKACCTFROM/ACCTTYPE",
		"BANKTRANLIST/DTSTART", "BANKTRANLIST/DTEND", "LEDGERBAL/BALAMT", "LEDGERBAL/DTASOF"} {
		if get[key], err = doc.one(key); err != nil {
			return nil, err
		}
	}
	if t := get["BANKACCTFROM/ACCTTYPE"]; t != chequingType {
		return nil, fmt.Errorf("rbcqbo: account type %q is not %s", t, chequingType)
	}
	currency := get["STMTRS/CURDEF"]
	decimals, ok := money.Decimals(currency)
	if !ok {
		return nil, fmt.Errorf("rbcqbo: unsupported currency %q", currency)
	}

	s := statement.Statement{
		Account:  get["BANKACCTFROM/ACCTID"],
		IDMethod: "content",
		Currency: currency,
		Kind:     statement.Chequing,
	}
	if s.From, err = parseDate(get["BANKTRANLIST/DTSTART"]); err != nil {
		return nil, err
	}
	if s.To, err = parseDate(get["BANKTRANLIST/DTEND"]); err != nil {
		return nil, err
	}
	// The ledger balance is as of DTASOF, the download date, and covers every
	// row up to then. RBC sets DTEND to the newest row's date, so a DTASOF a
	// few days later becomes To.
	asOf, err := parseDate(get["LEDGERBAL/DTASOF"])
	if err != nil {
		return nil, err
	}
	if asOf.Before(s.To) || asOf.After(s.To.AddDate(0, 0, maxAsOfGap)) {
		return nil, fmt.Errorf("rbcqbo: the balance is as of %s but the file ends %s; download through today",
			asOf.Format(time.DateOnly), s.To.Format(time.DateOnly))
	}
	s.To = asOf
	closing, err := parseAmount(get["LEDGERBAL/BALAMT"], decimals)
	if err != nil {
		return nil, err
	}

	seen := map[string]bool{}
	sum := money.Minor(0)
	for i, leaves := range doc.txns {
		tx, err := parseTxn(leaves, decimals)
		if err != nil {
			return nil, fmt.Errorf("rbcqbo: transaction %d: %w", i+1, err)
		}
		if tx.Date.Before(s.From) || tx.Date.After(s.To) {
			return nil, fmt.Errorf("rbcqbo: transaction %d: dated outside the period", i+1)
		}
		// A repeated FITID would make the ledger drop one of the rows.
		if seen[tx.SourceID] {
			return nil, fmt.Errorf("rbcqbo: transaction %d: FITID repeats an earlier one", i+1)
		}
		seen[tx.SourceID] = true
		sum += tx.Amount
		s.Txns = append(s.Txns, tx)
	}
	// RBC lists the newest row first, within a day too; statements are oldest
	// first. Reversing before the stable sort keeps same-day rows oldest first.
	slices.Reverse(s.Txns)
	slices.SortStableFunc(s.Txns, func(a, b statement.Txn) int { return a.Date.Compare(b.Date) })

	opening := closing - sum
	s.Opening, s.Closing = &opening, &closing
	return []statement.Statement{s}, nil
}

// parseTxn turns the leaves of one <STMTTRN> into a Txn.
func parseTxn(leaves map[string]string, decimals int) (statement.Txn, error) {
	for _, tag := range []string{"DTPOSTED", "TRNAMT", "FITID", "NAME"} {
		if _, ok := leaves[tag]; !ok {
			return statement.Txn{}, fmt.Errorf("<%s> not found", tag)
		}
	}
	if leaves["FITID"] == "" {
		return statement.Txn{}, errors.New("empty <FITID>")
	}
	date, err := parseDate(leaves["DTPOSTED"])
	if err != nil {
		return statement.Txn{}, err
	}
	amount, err := parseAmount(leaves["TRNAMT"], decimals)
	if err != nil {
		return statement.Txn{}, err
	}
	desc := leaves["NAME"]
	if memo := leaves["MEMO"]; memo != "" {
		desc += " / " + memo
	}
	return statement.Txn{Date: date, Amount: amount, Description: desc, SourceID: leaves["FITID"]}, nil
}

// parseDate reads an OFX date such as 20240331 or 20240331120000.000[-5:EST].
func parseDate(s string) (time.Time, error) {
	if len(s) < 8 {
		return time.Time{}, fmt.Errorf("rbcqbo: bad date %q", s)
	}
	t, err := time.Parse("20060102", s[:8])
	if err != nil {
		return time.Time{}, fmt.Errorf("rbcqbo: bad date %q: %w", s, err)
	}
	return t, nil
}

// parseAmount reads a signed OFX amount; a leading "+" is allowed.
func parseAmount(s string, decimals int) (money.Minor, error) {
	text, plus := strings.CutPrefix(s, "+")
	if plus && strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("rbcqbo: bad amount %q", s)
	}
	return money.Parse(text, decimals)
}
