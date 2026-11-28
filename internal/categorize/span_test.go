package categorize

import (
	"testing"

	"finex/internal/ledger"
)

func TestSpanAgreesWithMatches(t *testing.T) {
	cases := []struct {
		mode               ledger.MatchMode
		pattern, desc      string
		before, hit, after string
		ok                 bool
	}{
		{ledger.Contains, "sample cafe", "Card at SAMPLE Cafe #12", "Card at ", "SAMPLE Cafe", " #12", true},
		{ledger.Contains, "  cafe ", "  Sample Cafe  ", "  Sample ", "Cafe", "  ", true},
		{ledger.Contains, "a", "Banana", "B", "a", "nana", true},
		{ledger.Contains, "cafe", "Sample Market", "", "", "", false},
		{ledger.Contains, "é", "CAFÉ Münster", "CAF", "É", " Münster", true},
		{ledger.Contains, "münster", "CAFÉ MÜNSTER", "CAFÉ ", "MÜNSTER", "", true},
		{ledger.Contains, "i", "İstanbul", "", "İ", "stanbul", true}, // lower(İ) is two runes; offsets stay on İ
		{ledger.Contains, "   ", "Sample Cafe", "", "", "", false},
		{ledger.Contains, "", "Sample Cafe", "", "", "", false},
		{ledger.Exact, "sample cafe", "  SAMPLE Cafe ", "  ", "SAMPLE Cafe", " ", true},
		{ledger.Exact, " Sample Cafe ", "Sample Cafe", "", "Sample Cafe", "", true},
		{ledger.Exact, "sample", "Sample Cafe", "", "", "", false},
		{ledger.Exact, "", "  ", "", "", "", false},
		{ledger.MatchMode("regex"), "cafe", "Sample Cafe", "", "", "", false},
	}
	for _, c := range cases {
		before, hit, after, ok := Span(c.mode, c.pattern, c.desc)
		if want := matches(c.mode, c.pattern, c.desc); ok != want {
			t.Errorf("Span(%q, %q, %q) ok = %v, matches = %v", c.mode, c.pattern, c.desc, ok, want)
		}
		if before != c.before || hit != c.hit || after != c.after || ok != c.ok {
			t.Errorf("Span(%q, %q, %q) = %q|%q|%q, %v; want %q|%q|%q, %v",
				c.mode, c.pattern, c.desc, before, hit, after, ok, c.before, c.hit, c.after, c.ok)
		}
		if ok && before+hit+after != c.desc {
			t.Errorf("Span(%q, %q, %q) parts rejoin to %q", c.mode, c.pattern, c.desc, before+hit+after)
		}
	}
}
