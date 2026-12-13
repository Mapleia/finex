// Package pairing decides which stored rows are the two sides of one transfer.
//
// Candidates come only from the amount, its sign, the accounts and the dates,
// never from a description; a source id both sides share, in a format that
// declares shared ids, is the one exception. Every call reads the whole
// ledger, and an automatic decision is asked about again when a later row
// contradicts it, until a side is exported or held in a saved export.
package pairing

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/statement"
)

// Side is one row of a transfer with its wallet and currency.
type Side struct {
	Txn              ledger.Txn
	Wallet, Currency string
}

// Candidate is a row that could be the other side of a question's row.
type Candidate struct {
	Side
	MirrorPairID int64  // non-zero: this row was sent to a mirrored wallet; pairing with it undoes that
	MirrorWallet string // that mirrored wallet's name
}

// Question is a row whose other side the user must pick.
type Question struct {
	Row        Side
	Candidates []Candidate // newest first
	SendTo     string      // a mirrored account ID a pair rule names for Row, offered as one more choice; "" when none
}

// Offer is a row the user may send to one of Wallets.
type Offer struct {
	Row     Side
	Wallets []ledger.Account // mirrored wallets in the row's currency, by wallet name
}

// Unpaired is a Transfer row in no live pair that no question or offer lists.
// Candidates are the rows it could pair with, newest first, as a question's.
type Unpaired struct {
	Row        Side
	Candidates []Candidate
}

// Pairing is a stored pair with both sides.
type Pairing struct {
	ID      int64
	How     ledger.PairHow
	Out, In Side
}

// Result counts the pairs Auto made.
type Result struct{ ByID, ByAmount, Mirrored int }

// Remember asks Confirm to store a pair rule with the pair.
type Remember struct {
	TxnID   int64  // OutID or InID: the rule is on that row's account
	Pattern string // contains, on that row's description
}

// node is one stored row and what pairing knows of it.
type node struct {
	Side
	mirrored     bool   // in a mirrored account
	open         bool   // tracked and in no live pair
	autoPair     int64  // live ByAmount pair with both sides unexported: Auto may ask about it again
	mirrorPair   int64  // live ByMirror pair whose generated row is unexported, when this is its source
	mirrorWallet string // that pair's mirrored wallet
	sendTo       string // see Question.SendTo
	autoMirror   string // a mirrored account Auto sends this row to
}

// state is the whole ledger as pairing sees it, with the candidate graph.
type state struct {
	accounts map[string]ledger.Account
	rows     map[int64]*node
	order    []*node // newest first
	pairs    []ledger.Pair
	refused  map[[2]int64]bool // out, in
	mrefused map[ledger.MirrorRefusal]bool
	rules    []ledger.PairRule
	cands    map[int64][]*node // amount candidates, newest first
}

func load(led *ledger.Ledger) (*state, error) {
	accts, err := led.Accounts()
	if err != nil {
		return nil, err
	}
	s := &state{accounts: map[string]ledger.Account{}, rows: map[int64]*node{},
		refused: map[[2]int64]bool{}, mrefused: map[ledger.MirrorRefusal]bool{}, cands: map[int64][]*node{}}
	for _, a := range accts {
		s.accounts[a.ID] = a
		txns, err := led.Txns(a.ID)
		if err != nil {
			return nil, err
		}
		for _, x := range txns {
			n := &node{Side: Side{x, a.Wallet, a.Currency}, mirrored: a.Kind == statement.Mirrored}
			n.open = !n.mirrored
			s.rows[x.ID] = n
			s.order = append(s.order, n)
		}
	}
	slices.SortFunc(s.order, func(a, b *node) int {
		if c := b.Txn.Date.Compare(a.Txn.Date); c != 0 {
			return c
		}
		return int(b.Txn.ID - a.Txn.ID)
	})
	if s.pairs, err = led.Pairs(); err != nil {
		return nil, err
	}
	for _, p := range s.pairs {
		if p.Refused {
			s.refused[[2]int64{p.OutID, p.InID}] = true
			continue
		}
		o, i := s.rows[p.OutID], s.rows[p.InID]
		o.open, i.open = false, false
		if p.How == ledger.ByAmount && !exported(o.Txn) && !exported(i.Txn) {
			o.autoPair, i.autoPair = p.ID, p.ID
		}
		if p.How == ledger.ByMirror {
			gen, src := i, o
			if o.mirrored {
				gen, src = o, i
			}
			if !exported(gen.Txn) {
				src.mirrorPair, src.mirrorWallet = p.ID, gen.Wallet
			}
		}
	}
	refs, err := led.MirrorRefusals()
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		s.mrefused[r] = true
	}
	if s.rules, err = led.PairRules(); err != nil {
		return nil, err
	}
	s.graph()
	return s, nil
}

// exported reports whether x is in Spendee, or in a saved export the user
// hasn't confirmed yet (ledger.Hold); pairing changes neither.
func exported(x ledger.Txn) bool { return x.BatchID != 0 || x.Held }

// matching returns the rules that match n on its own account.
func (s *state) matching(n *node) []ledger.PairRule {
	var out []ledger.PairRule
	for _, r := range s.rules {
		if r.AccountID == n.Txn.AccountID && r.Mode.Matches(r.Pattern, n.Txn.Description) {
			out = append(out, r)
		}
	}
	return out
}

// graph fills s.cands, then each open row's sendTo and autoMirror.
func (s *state) graph() {
	type key struct {
		currency string
		size     money.Minor
	}
	ins := map[key][]*node{}
	var outs []*node
	for _, n := range s.order {
		if !(n.open || n.autoPair != 0 || n.mirrorPair != 0) || !n.Txn.Movable() {
			continue
		}
		switch {
		case n.Txn.Amount < 0:
			outs = append(outs, n)
		case n.Txn.Amount > 0:
			k := key{n.Currency, n.Txn.Amount}
			ins[k] = append(ins[k], n)
		}
	}
	raw := map[int64][]*node{}
	for _, o := range outs {
		for _, i := range ins[key{o.Currency, -o.Txn.Amount}] {
			switch {
			case o.Txn.AccountID == i.Txn.AccountID, !ledger.Near(o.Txn, i.Txn), s.refused[[2]int64{o.Txn.ID, i.Txn.ID}],
				exported(o.Txn) && exported(i.Txn), o.mirrorPair != 0 && i.mirrorPair != 0:
				continue
			}
			raw[o.Txn.ID] = append(raw[o.Txn.ID], i)
			raw[i.Txn.ID] = append(raw[i.Txn.ID], o)
		}
	}
	// A rule to a mirrored wallet is left out here: it may send a row away
	// only when no tracked candidate exists (see below).
	allowed := map[int64][]string{}
	for id := range raw {
		for _, r := range s.matching(s.rows[id]) {
			if s.accounts[r.OtherAccountID].Kind != statement.Mirrored {
				allowed[id] = append(allowed[id], r.OtherAccountID)
			}
		}
	}
	keeps := func(n, c *node) bool {
		a := allowed[n.Txn.ID]
		return len(a) == 0 || slices.Contains(a, c.Txn.AccountID)
	}
	step := map[int64][]*node{}
	for id, cs := range raw {
		for _, c := range cs {
			if keeps(s.rows[id], c) && keeps(c, s.rows[id]) {
				step[id] = append(step[id], c)
			}
		}
	}
	// A row with exactly one candidate ruled to it keeps only that one.
	only := map[int64]*node{}
	for id, cs := range step {
		var ruled []*node
		for _, c := range cs {
			if slices.ContainsFunc(s.matching(c), func(r ledger.PairRule) bool { return r.OtherAccountID == s.rows[id].Txn.AccountID }) {
				ruled = append(ruled, c)
			}
		}
		if len(ruled) == 1 {
			only[id] = ruled[0]
		}
	}
	keep2 := func(n, c *node) bool { o := only[n.Txn.ID]; return o == nil || o == c }
	for id, cs := range step {
		for _, c := range cs {
			if keep2(s.rows[id], c) && keep2(c, s.rows[id]) {
				s.cands[id] = append(s.cands[id], c)
			}
		}
	}
	pos := map[*node]int{}
	for i, n := range s.order {
		pos[n] = i
	}
	for _, cs := range s.cands {
		slices.SortFunc(cs, func(a, b *node) int { return pos[a] - pos[b] })
	}

	for _, n := range s.order {
		if !n.open || exported(n.Txn) || !n.Txn.Movable() || n.Txn.Amount == 0 {
			continue
		}
		var others []string
		for _, r := range s.matching(n) {
			if !slices.Contains(others, r.OtherAccountID) {
				others = append(others, r.OtherAccountID)
			}
		}
		if len(others) != 1 {
			continue
		}
		m := s.accounts[others[0]]
		if m.Kind != statement.Mirrored || m.Currency != n.Currency || s.mrefused[ledger.MirrorRefusal{TxnID: n.Txn.ID, AccountID: m.ID}] {
			continue
		}
		if len(s.cands[n.Txn.ID]) > 0 {
			n.sendTo = m.ID
		} else {
			n.autoMirror = m.ID
		}
	}
}

// questions returns the rows the user must decide, newest first.
func (s *state) questions() []Question {
	var out []Question
	for _, n := range s.order {
		cs := s.cands[n.Txn.ID]
		if !n.open {
			continue
		}
		ask := n.sendTo != "" || (n.Txn.Amount < 0 && len(cs) >= 2) ||
			slices.ContainsFunc(cs, func(c *node) bool { return c.mirrorPair != 0 })
		if !ask && n.Txn.Amount > 0 && len(cs) >= 2 {
			ask = !slices.ContainsFunc(cs, func(c *node) bool { return len(s.cands[c.Txn.ID]) != 1 })
		}
		if !ask {
			continue
		}
		out = append(out, Question{Row: n.Side, Candidates: candidates(cs), SendTo: n.sendTo})
	}
	return out
}

// candidates converts graph nodes to candidates, keeping their order.
func candidates(cs []*node) []Candidate {
	var out []Candidate
	for _, c := range cs {
		out = append(out, Candidate{c.Side, c.mirrorPair, c.mirrorWallet})
	}
	return out
}

// unpaired returns the unexported rows categorized TransferCategory that are in
// no live pair and in neither qs nor os, newest first.
func (s *state) unpaired(qs []Question, os []Offer) []Unpaired {
	listed := map[int64]bool{}
	for _, q := range qs {
		listed[q.Row.Txn.ID] = true
	}
	for _, o := range os {
		listed[o.Row.Txn.ID] = true
	}
	var out []Unpaired
	for _, n := range s.order {
		if n.open && !exported(n.Txn) && n.Txn.Category == ledger.TransferCategory && !listed[n.Txn.ID] {
			out = append(out, Unpaired{n.Side, candidates(s.cands[n.Txn.ID])})
		}
	}
	return out
}

// offers returns the rows the user may send to a mirrored wallet, newest first.
func (s *state) offers(qs []Question) []Offer {
	var mirrors []ledger.Account
	for _, a := range s.accounts {
		if a.Kind == statement.Mirrored {
			mirrors = append(mirrors, a)
		}
	}
	slices.SortFunc(mirrors, func(a, b ledger.Account) int { return strings.Compare(a.Wallet, b.Wallet) })
	asked := map[int64]bool{}
	for _, q := range qs {
		asked[q.Row.Txn.ID] = true
	}
	var out []Offer
	for _, n := range s.order {
		if !n.open || exported(n.Txn) || !n.Txn.Movable() || n.Txn.Amount == 0 || asked[n.Txn.ID] {
			continue
		}
		o := Offer{Row: n.Side}
		for _, m := range mirrors {
			if m.Currency == n.Currency && !s.mrefused[ledger.MirrorRefusal{TxnID: n.Txn.ID, AccountID: m.ID}] {
				o.Wallets = append(o.Wallets, m)
			}
		}
		if len(o.Wallets) > 0 {
			out = append(out, o)
		}
	}
	return out
}

// Auto stores every unambiguous pair: id pairs among the rows of the formats
// listed in shared (parser IDs whose Parser.SharedIDs is set), then rows a
// pair rule sends to a mirrored wallet, then amount pairs. An id pair takes
// precedence: an automatic amount pair holding one of its rows is dropped
// first, so the order files arrive in doesn't matter. Before the mirrors it
// drops each automatic amount pair (both sides unexported) that a rival row
// has made ambiguous, without refusing it, so it is asked about. It reads
// the whole ledger. A write the ledger refuses is skipped and reported; the others are
// still stored.
func Auto(led *ledger.Ledger, shared []string, now time.Time) (Result, error) {
	var res Result
	var errs []error
	s, err := load(led)
	if err != nil {
		return res, err
	}
	// reload re-reads the ledger after a write; fail returns what was stored
	// with every error so far.
	reload := func() (err error) { s, err = load(led); return err }
	fail := func(err error) (Result, error) { return res, errors.Join(append(errs, err)...) }
	ps, drop := s.idPairs(shared)
	if len(drop) > 0 {
		_, err := storeEach(drop, led.DropAutoPairs)
		errs = append(errs, wrap("dropping amount pairs for id pairs", err))
		if err := reload(); err != nil {
			return fail(err)
		}
		// An id pair whose amount pair couldn't be dropped waits.
		ps = slices.DeleteFunc(ps, func(p ledger.NewPair) bool { return !s.rows[p.OutID].open || !s.rows[p.InID].open })
	}
	if len(ps) > 0 {
		n, err := storeEach(ps, func(b []ledger.NewPair) error { return led.AddPairs(b, nil, now) })
		res.ByID = n
		errs = append(errs, wrap("pairing by id", err))
		if err := reload(); err != nil {
			return fail(err)
		}
	}
	if drop := s.ambiguousAutoPairs(); len(drop) > 0 {
		_, err := storeEach(drop, led.DropAutoPairs)
		errs = append(errs, wrap("reopening automatic pairs", err))
		if err := reload(); err != nil {
			return fail(err)
		}
	}
	send := map[string][]int64{}
	var targets []string
	for _, n := range s.order {
		if n.autoMirror != "" {
			if send[n.autoMirror] == nil {
				targets = append(targets, n.autoMirror)
			}
			send[n.autoMirror] = append(send[n.autoMirror], n.Txn.ID)
		}
	}
	slices.Sort(targets)
	for _, acct := range targets {
		n, err := storeEach(send[acct], func(ids []int64) error {
			_, err := led.AddMirrorRows(acct, ids, nil, now)
			return err
		})
		res.Mirrored += n
		errs = append(errs, wrap(fmt.Sprintf("sending rows to mirrored account %q", acct), err))
	}
	if len(targets) > 0 {
		if err := reload(); err != nil {
			return fail(err)
		}
	}
	ps = nil
	for _, o := range s.order {
		cs := s.cands[o.Txn.ID]
		if o.Txn.Amount >= 0 || len(cs) != 1 {
			continue
		}
		i := cs[0]
		if !o.open || !i.open || o.sendTo != "" || i.sendTo != "" || len(s.cands[i.Txn.ID]) != 1 {
			continue
		}
		ps = append(ps, ledger.NewPair{OutID: o.Txn.ID, InID: i.Txn.ID, How: ledger.ByAmount})
	}
	if len(ps) > 0 {
		n, err := storeEach(ps, func(b []ledger.NewPair) error { return led.AddPairs(b, nil, now) })
		res.ByAmount = n
		errs = append(errs, wrap("pairing by amount", err))
	}
	return res, errors.Join(errs...)
}

// wrap prefixes err with what was being done; nil stays nil.
func wrap(doing string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", doing, err)
}

// storeEach writes items in one call. When that is refused it writes them one
// at a time, skipping each one refused, so one bad item can't block the rest.
// It returns how many were written and the refusals.
func storeEach[T any](items []T, write func([]T) error) (int, error) {
	err := write(items)
	if err == nil {
		return len(items), nil
	}
	if len(items) == 1 {
		return 0, err
	}
	var n int
	var errs []error
	for _, x := range items {
		if err := write([]T{x}); err != nil {
			errs = append(errs, err)
			continue
		}
		n++
	}
	return n, errors.Join(errs...)
}

// ambiguousAutoPairs returns the automatic amount pairs whose sides are no
// longer each other's only candidate.
func (s *state) ambiguousAutoPairs() []int64 {
	var out []int64
	for _, p := range s.pairs {
		if p.Refused || s.rows[p.OutID].autoPair != p.ID {
			continue
		}
		o, i := s.rows[p.OutID], s.rows[p.InID]
		co, ci := s.cands[o.Txn.ID], s.cands[i.Txn.ID]
		if len(co) != 1 || co[0] != i || len(ci) != 1 {
			out = append(out, p.ID)
		}
	}
	return out
}

// idPairs returns the id pairs among the rows of a shared format: rows that
// share a bare source id within that format, exactly one out and one in per
// id, in different accounts, within the window, and not refused. Amounts may
// differ: the two sides of a conversion are in different currencies. A row
// may be open or in an automatic amount pair; drop lists those amount pairs.
func (s *state) idPairs(shared []string) (ps []ledger.NewPair, drop []int64) {
	type key struct{ format, id string }
	type group struct{ outs, ins []*node }
	groups := map[key]*group{}
	var keys []key
	for _, n := range s.order {
		k := key{n.Txn.Format, ledger.BareSourceID(n.Txn.SourceID)}
		if !(n.open || n.autoPair != 0) || k.id == "" || n.Txn.Amount == 0 || !n.Txn.Movable() || !slices.Contains(shared, k.format) {
			continue
		}
		g := groups[k]
		if g == nil {
			g = &group{}
			groups[k] = g
			keys = append(keys, k)
		}
		if n.Txn.Amount < 0 {
			g.outs = append(g.outs, n)
		} else {
			g.ins = append(g.ins, n)
		}
	}
	for _, k := range keys {
		g := groups[k]
		if len(g.outs) != 1 || len(g.ins) != 1 {
			continue
		}
		o, i := g.outs[0], g.ins[0]
		if o.Txn.AccountID == i.Txn.AccountID || !ledger.Near(o.Txn, i.Txn) || s.refused[[2]int64{o.Txn.ID, i.Txn.ID}] ||
			(exported(o.Txn) && exported(i.Txn)) {
			continue
		}
		ps = append(ps, ledger.NewPair{OutID: o.Txn.ID, InID: i.Txn.ID, How: ledger.ByID})
		for _, p := range []int64{o.autoPair, i.autoPair} {
			if p != 0 && !slices.Contains(drop, p) {
				drop = append(drop, p)
			}
		}
	}
	return ps, drop
}

// Questions returns the rows whose other side the user must pick, newest
// Row first.
func Questions(led *ledger.Ledger) ([]Question, error) {
	s, err := load(led)
	if err != nil {
		return nil, err
	}
	return s.questions(), nil
}

// Offers returns the rows the user may send to a mirrored wallet, newest Row
// first; empty when there is no mirrored wallet.
func Offers(led *ledger.Ledger) ([]Offer, error) {
	s, err := load(led)
	if err != nil {
		return nil, err
	}
	return s.offers(s.questions()), nil
}

// UnpairedTransfers returns the rows the user marked as transfers that still
// have no other side, newest Row first. A row a question or an offer lists is
// left out. Candidates follow the same rules as Questions.
func UnpairedTransfers(led *ledger.Ledger) ([]Unpaired, error) {
	s, err := load(led)
	if err != nil {
		return nil, err
	}
	qs := s.questions()
	return s.unpaired(qs, s.offers(qs)), nil
}

// errStale is the refusal for a choice the ledger no longer offers.
var errStale = errors.New("these two rows aren't a transfer candidate any more; reload")

// Confirm pairs outID and inID as the user chose, ByUser, with a pair rule
// when remember is set. The pair must be among the candidates recomputed now.
// A candidate that was sent to a mirrored wallet takes the mirror's place.
// The caller runs Auto after it.
func Confirm(led *ledger.Ledger, outID, inID int64, remember *Remember, now time.Time) error {
	if outID == 0 || inID == 0 {
		return errors.New("transaction id is zero")
	}
	s, err := load(led)
	if err != nil {
		return err
	}
	o, i := s.rows[outID], s.rows[inID]
	// A side of an automatic pair is asked about only after Auto drops it.
	if o == nil || i == nil || o.Txn.Amount >= 0 || o.autoPair != 0 || i.autoPair != 0 || !slices.Contains(s.cands[outID], i) {
		return errStale
	}
	var rule *ledger.PairRule
	if remember != nil {
		src, other := o, i
		switch remember.TxnID {
		case outID:
		case inID:
			src, other = i, o
		default:
			return fmt.Errorf("the row to remember, %d, is not one of the pair", remember.TxnID)
		}
		if rule, err = s.newRule(src, other.Txn.AccountID, remember.Pattern); err != nil {
			return err
		}
	}
	p := ledger.NewPair{OutID: outID, InID: inID, How: ledger.ByUser}
	switch {
	case o.mirrorPair != 0:
		err = led.ReplaceMirror(o.mirrorPair, p, rule, now)
	case i.mirrorPair != 0:
		err = led.ReplaceMirror(i.mirrorPair, p, rule, now)
	default:
		err = led.AddPairs([]ledger.NewPair{p}, rule, now)
	}
	return err
}

// newRule returns the contains rule from src to otherAccount, or nil when the
// same rule is already stored.
func (s *state) newRule(src *node, otherAccount, pattern string) (*ledger.PairRule, error) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return nil, errors.New("the pattern to remember is empty")
	}
	r := ledger.PairRule{AccountID: src.Txn.AccountID, Mode: ledger.Contains, Pattern: pattern, OtherAccountID: otherAccount}
	for _, x := range s.rules {
		x.ID = 0
		if x == r {
			return nil, nil
		}
	}
	return &r, nil
}

// MirrorTo sends row txnID to mirrored account accountID. When remember is
// true the choice is saved as a pair rule on pattern, which must not be
// blank; when false, no rule is saved and pattern is ignored. The row must be
// offered that wallet now, or be a question's Row whose SendTo is accountID.
// The caller runs Auto after it.
func MirrorTo(led *ledger.Ledger, txnID int64, accountID string, remember bool, pattern string, now time.Time) error {
	if txnID == 0 {
		return errors.New("transaction id is zero")
	}
	if accountID == "" {
		return errors.New("account ID is empty")
	}
	if remember && strings.TrimSpace(pattern) == "" {
		return errors.New("the pattern to remember is empty")
	}
	s, err := load(led)
	if err != nil {
		return err
	}
	qs := s.questions()
	ok := slices.ContainsFunc(qs, func(q Question) bool { return q.Row.Txn.ID == txnID && q.SendTo == accountID })
	for _, o := range s.offers(qs) {
		if o.Row.Txn.ID == txnID && slices.ContainsFunc(o.Wallets, func(a ledger.Account) bool { return a.ID == accountID }) {
			ok = true
		}
	}
	if !ok {
		return fmt.Errorf("transaction %d can't be sent to account %q; reload", txnID, accountID)
	}
	var rule *ledger.PairRule
	if remember {
		if rule, err = s.newRule(s.rows[txnID], accountID, pattern); err != nil {
			return err
		}
	}
	_, err = led.AddMirrorRows(accountID, []int64{txnID}, rule, now)
	return err
}

// Pending returns the live pairs with a side not in Spendee, newest first. A
// held side counts as not in Spendee here.
func Pending(led *ledger.Ledger) ([]Pairing, error) {
	s, err := load(led)
	if err != nil {
		return nil, err
	}
	var out []Pairing
	for _, p := range slices.Backward(s.pairs) {
		o, i := s.rows[p.OutID], s.rows[p.InID]
		if p.Refused || (o.Txn.BatchID != 0 && i.Txn.BatchID != 0) {
			continue
		}
		out = append(out, Pairing{p.ID, p.How, o.Side, i.Side})
	}
	return out, nil
}

// Reject answers row rowID's question with "none of these". Each current
// candidate pair, and the SendTo mirror when set, is refused so the question
// doesn't come back, and the row stays unpaired. The caller runs Auto after
// it, since a refused edge may leave another match unambiguous.
func Reject(led *ledger.Ledger, rowID int64, now time.Time) error {
	if rowID == 0 {
		return errors.New("transaction id is zero")
	}
	s, err := load(led)
	if err != nil {
		return err
	}
	qs := s.questions()
	i := slices.IndexFunc(qs, func(q Question) bool { return q.Row.Txn.ID == rowID })
	if i < 0 {
		return fmt.Errorf("transaction %d isn't asked about any more; reload", rowID)
	}
	q := qs[i]
	var ps []ledger.NewPair
	for _, c := range q.Candidates {
		p := ledger.NewPair{OutID: rowID, InID: c.Txn.ID}
		if q.Row.Txn.Amount > 0 {
			p = ledger.NewPair{OutID: c.Txn.ID, InID: rowID}
		}
		ps = append(ps, p)
	}
	var ms []ledger.MirrorRefusal
	if q.SendTo != "" {
		ms = append(ms, ledger.MirrorRefusal{TxnID: rowID, AccountID: q.SendTo})
	}
	return led.Refuse(ps, ms, now)
}
