package appcore

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"finex/internal/categorize"
	"finex/internal/ledger"
	"finex/internal/pairing"
)

// TransferSide is one row of a transfer, with its amount in its account's decimals.
// Exported means in Spendee; Held means in a saved export not yet confirmed.
// Out is true for the side money leaves: the negative amount.
type TransferSide struct {
	TxnID                             int64
	Wallet, Date, Description, Amount string
	Exported, Held, Out               bool
}

// TransferCandidate is a row that could be the other side of a question's row.
type TransferCandidate struct {
	TransferSide
	MirrorWallet string // non-empty: pairing with this row undoes its send to that mirrored wallet
}

// UnpairedTransfer is a row categorized Transfer that is in no live pair and that no
// question or offer lists. Labels are its own, for "Not a transfer" to keep.
type UnpairedTransfer struct {
	Row        TransferSide
	Labels     []string
	Candidates []TransferCandidate // empty when no row in another wallet could be its other side
}

// WalletChoice is a wallet the user may pick.
type WalletChoice struct{ AccountID, Wallet string }

// TransferQuestion is a row whose other side the user must pick.
type TransferQuestion struct {
	Row        TransferSide
	Candidates []TransferCandidate
	SendTo     WalletChoice // AccountID "" when no pair rule names a mirrored wallet for Row
	Note       string       // "" for an ambiguous pair; else one of the two sentences in note
}

// MirrorOffer is a row the user may send to one of Wallets.
type MirrorOffer struct {
	Row     TransferSide
	Wallets []WalletChoice
}

// PairView is a pair with an unexported side.
type PairView struct {
	ID      int64
	How     string // "id" | "amount" | "user" | "mirror"
	Out, In TransferSide
	Refusal string // the sentence Unpair would refuse with; "" when Unpair is allowed
}

// PairRuleView is a pair rule: rows of Wallet whose description matches go to OtherWallet.
type PairRuleView struct {
	ID                                 int64
	Wallet, Mode, Pattern, OtherWallet string
}

// TransfersView is the Transfers screen. Every slice is non-nil.
type TransfersView struct {
	Questions []TransferQuestion
	Offers    []MirrorOffer
	Unpaired  []UnpairedTransfer
	Pairs     []PairView
	Rules     []PairRuleView
}

// PairRequest is the user's pick from a question's candidates.
type PairRequest struct {
	OutID, InID int64
	RuleTxnID   int64 // 0 = don't remember; else OutID or InID
	Pattern     string
}

// MirrorRequest sends a row to a mirrored wallet from its offer. No rule is
// saved unless Remember is set.
type MirrorRequest struct {
	TxnID     int64
	AccountID string // a mirrored wallet from the row's offer
	Remember  bool   // save the choice as a pair rule on Pattern
	Pattern   string // the words to remember; required when Remember, else ignored
}

// pairAll re-checks the rules (categorize.ApplyRules), runs the automatic
// pairing over the whole ledger, then re-checks the rules again for the rows
// pairing let go (a pair dropped for a rival row). It returns how many rows or
// pairs pairing made and how many distinct rows the rules changed the
// category or labels of, across both passes. Every write that can
// change a rule or a row's category ends with it, so the rules hold
// everywhere. A failure is notSaved, for atomic to roll back. The caller holds
// c.mu.
func (c *Core) pairAll() (paired, ruled int, err error) {
	changed := map[int64]bool{}
	rules := func() error {
		ids, err := categorize.ApplyRules(c.led)
		if err != nil {
			return notSaved("the rules couldn't run", err)
		}
		for _, id := range ids {
			changed[id] = true
		}
		return nil
	}
	if err := rules(); err != nil {
		return 0, 0, err
	}
	res, err := c.auto(c.led, c.cfg.Now())
	if err != nil {
		return 0, 0, notSaved("pairing couldn't finish", err)
	}
	if err := rules(); err != nil {
		return 0, 0, err
	}
	return res.ByID + res.ByAmount + res.Mirrored, len(changed), nil
}

// errNotSaved starts every error for a write that was rolled back.
var errNotSaved = errors.New("Not saved")

// notSaved is the error for a write rolled back because step failed: it says
// so first, then the step and err's own text.
func notSaved(step string, err error) error {
	return fmt.Errorf("%w: %s: %w", errNotSaved, step, err)
}

// atomic runs fn in one SQL transaction: all it writes is stored, or none of
// it. While fn runs, c.led is the transaction's ledger, so every helper fn
// calls joins it; fn must use no other ledger, which would wait forever for
// the transaction's connection. A refusal keeps its wording. Any other
// failure, fn's own database error or the commit, is returned as not saved.
// The caller holds c.mu.
func (c *Core) atomic(fn func() error) error {
	led := c.led
	defer func() { c.led = led }()
	ran := false
	err := led.Atomic(func(tx *ledger.Ledger) error {
		c.led = tx
		if err := fn(); err != nil {
			return err
		}
		ran = true
		return nil
	})
	switch {
	case err == nil || errors.Is(err, errNotSaved):
		return err
	case ran:
		return notSaved("the changes couldn't be committed", err)
	case ledger.IsStorageError(err):
		return notSaved("the change couldn't be stored", err)
	}
	return err
}

// pairedWrite runs write and then pairAll (the rules and pairing) in one
// transaction, under c.mu once the app is ready. An error, logged under step,
// means nothing was saved: write's own refusal as it is, or notSaved.
func (c *Core) pairedWrite(step string, write func() error) error {
	return callErr(c, step, func() error {
		return c.atomic(func() error {
			if err := write(); err != nil {
				return err
			}
			_, _, err := c.pairAll()
			return err
		})
	})
}

// maybeTransfersText is the note for n rows that could still be transfers to
// a wallet not imported yet; "" for none. It never blocks anything.
func maybeTransfersText(n int) string {
	switch n {
	case 0:
		return ""
	case 1:
		return "1 row could still be a transfer to a wallet you haven't imported yet."
	}
	return fmt.Sprintf("%d rows could still be transfers to a wallet you haven't imported yet.", n)
}

// transferSide converts a pairing side for the page.
func transferSide(s pairing.Side) (TransferSide, error) {
	amount, err := amountText(s.Txn.Amount, s.Currency)
	if err != nil {
		return TransferSide{}, err
	}
	return TransferSide{TxnID: s.Txn.ID, Wallet: s.Wallet, Date: s.Txn.Date.Format(time.DateOnly),
		Description: s.Txn.Description, Amount: amount, Exported: s.Txn.BatchID != 0,
		Held: s.Txn.Held && s.Txn.BatchID == 0, Out: s.Txn.Amount < 0}, nil
}

// transferCandidate converts a pairing candidate for the page.
func transferCandidate(c pairing.Candidate) (TransferCandidate, error) {
	side, err := transferSide(c.Side)
	return TransferCandidate{side, c.MirrorWallet}, err
}

// Transfers returns what the Transfers screen shows: the questions, the rows
// that may go to a mirrored wallet, the Transfer rows still without a pair, the pairs with an unexported side and the
// pair rules. Go recomputes all of it; the page sends nothing.
func (c *Core) Transfers() (TransfersView, error) {
	return call(c, "transfers", c.transfers)
}

func (c *Core) transfers() (TransfersView, error) {
	v := TransfersView{Questions: []TransferQuestion{}, Offers: []MirrorOffer{}, Unpaired: []UnpairedTransfer{}, Pairs: []PairView{}, Rules: []PairRuleView{}}
	accts, err := c.led.Accounts()
	if err != nil {
		return v, err
	}
	wallets := map[string]string{}
	for _, a := range accts {
		wallets[a.ID] = a.Wallet
	}
	qs, err := pairing.Questions(c.led)
	if err != nil {
		return v, err
	}
	for _, q := range qs {
		row, err := transferSide(q.Row)
		if err != nil {
			return v, err
		}
		tq := TransferQuestion{Row: row, Candidates: []TransferCandidate{}}
		for _, cand := range q.Candidates {
			tc, err := transferCandidate(cand)
			if err != nil {
				return v, err
			}
			tq.Candidates = append(tq.Candidates, tc)
			if tq.Note == "" && cand.MirrorWallet != "" {
				tq.Note = "This looks like the other side of a row you sent to " + cand.MirrorWallet + "."
			}
		}
		if q.SendTo != "" {
			tq.SendTo = WalletChoice{q.SendTo, wallets[q.SendTo]}
			if tq.Note == "" {
				tq.Note = "A pair rule sends rows like this to " + tq.SendTo.Wallet + ", but a matching row is in a tracked wallet."
			}
		}
		v.Questions = append(v.Questions, tq)
	}
	offers, err := pairing.Offers(c.led)
	if err != nil {
		return v, err
	}
	for _, o := range offers {
		row, err := transferSide(o.Row)
		if err != nil {
			return v, err
		}
		mo := MirrorOffer{Row: row, Wallets: []WalletChoice{}}
		for _, w := range o.Wallets {
			mo.Wallets = append(mo.Wallets, WalletChoice{w.ID, w.Wallet})
		}
		v.Offers = append(v.Offers, mo)
	}
	unpaired, err := pairing.UnpairedTransfers(c.led)
	if err != nil {
		return v, err
	}
	for _, u := range unpaired {
		row, err := transferSide(u.Row)
		if err != nil {
			return v, err
		}
		ut := UnpairedTransfer{Row: row, Labels: append([]string{}, u.Row.Txn.Labels...), Candidates: []TransferCandidate{}}
		for _, cand := range u.Candidates {
			tc, err := transferCandidate(cand)
			if err != nil {
				return v, err
			}
			ut.Candidates = append(ut.Candidates, tc)
		}
		v.Unpaired = append(v.Unpaired, ut)
	}
	pairs, err := pairing.Pending(c.led)
	if err != nil {
		return v, err
	}
	for _, p := range pairs {
		out, err := transferSide(p.Out)
		if err != nil {
			return v, err
		}
		in, err := transferSide(p.In)
		if err != nil {
			return v, err
		}
		refusal, err := c.led.UnpairRefusal(p.ID)
		if err != nil {
			return v, err
		}
		if refusal != "" {
			refusal = sentence(errors.New(refusal)).Error()
		}
		v.Pairs = append(v.Pairs, PairView{p.ID, string(p.How), out, in, refusal})
	}
	rules, err := c.led.PairRules()
	if err != nil {
		return v, err
	}
	for _, r := range rules {
		v.Rules = append(v.Rules, PairRuleView{r.ID, wallets[r.AccountID], string(r.Mode), r.Pattern, wallets[r.OtherAccountID]})
	}
	return v, nil
}

// ConfirmPair pairs the two rows as the user picked them. Go checks that they
// are still a candidate pair; a candidate that was sent to a mirrored wallet
// takes the mirror's place. RuleTxnID, when set, remembers Pattern as a pair
// rule on that row's account. An error means nothing was written.
func (c *Core) ConfirmPair(r PairRequest) error {
	return c.pairedWrite("confirm pair", func() error {
		if r.OutID == 0 || r.InID == 0 {
			return errors.New("Pick the two rows to pair.")
		}
		var remember *pairing.Remember
		if r.RuleTxnID != 0 {
			if r.RuleTxnID != r.OutID && r.RuleTxnID != r.InID {
				return errors.New("The row to remember isn't one of the pair.")
			}
			if strings.TrimSpace(r.Pattern) == "" {
				return errors.New("Write the words to remember.")
			}
			remember = &pairing.Remember{TxnID: r.RuleTxnID, Pattern: r.Pattern}
		}
		return pairing.Confirm(c.led, r.OutID, r.InID, remember, c.cfg.Now())
	})
}

// MirrorTo sends a row to a mirrored wallet from its offer. With Remember it
// also saves Pattern as a pair rule, and a blank Pattern is refused; without it
// no rule is saved and Pattern is ignored. An error means nothing was written.
func (c *Core) MirrorTo(r MirrorRequest) error {
	return c.pairedWrite("mirror to", func() error {
		if _, err := c.walletsAccount(r.AccountID); err != nil {
			return err
		}
		return pairing.MirrorTo(c.led, r.TxnID, r.AccountID, r.Remember, r.Pattern, c.cfg.Now())
	})
}

// NoneOfThese answers a question with "none of these": its candidates are
// refused and the row stays unpaired.
func (c *Core) NoneOfThese(rowID int64) error {
	return c.pairedWrite("none of these", func() error { return pairing.Reject(c.led, rowID, c.cfg.Now()) })
}

// Unpair undoes a pair. The ledger refuses one already in Spendee or a saved
// export on both sides, or a mirrored row that is. The rules and pairing then
// run (pairAll), so a side pairing took from a rule gets its category back.
func (c *Core) Unpair(id int64) error {
	return c.pairedWrite("unpair", func() error { return c.led.Unpair(id) })
}

// RemovePairRule deletes a pair rule and runs pairing again, since rows the
// rule held back may now pair. Pairs made with the rule stay.
func (c *Core) RemovePairRule(id int64) error {
	return c.pairedWrite("remove pair rule", func() error { return c.led.RemovePairRule(id) })
}
