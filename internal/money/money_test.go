package money

import "testing"

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in   string
		dec  int
		want Minor
		err  bool
	}{
		{"3.42", 2, 342, false}, {"$1,234.56", 2, 123456, false},
		{"-$41.27", 2, -4127, false}, {"- $5.00", 2, -500, false},
		{"$ 5.00", 2, 500, false}, {"-$0.05", 2, -5, false},
		{"1.5", 2, 150, false}, {"7", 2, 700, false},
		{"1,000", 0, 1000, false}, {"1000.00", 0, 1000, false},
		{"12.345", 2, 0, true}, {"", 2, 0, true}, {"1.2.3", 2, 0, true}, {"abc", 2, 0, true},
	} {
		got, err := Parse(c.in, c.dec)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("Parse(%q,%d) = %d,%v", c.in, c.dec, got, err)
		}
	}
}

func TestFormat(t *testing.T) {
	cases := map[string]string{Format(-4127, 2): "-41.27", Format(5, 2): "0.05", Format(-5, 2): "-0.05", Format(1000, 0): "1000", Format(0, 2): "0.00"}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestDecimals(t *testing.T) {
	if d, ok := Decimals("JPY"); !ok || d != 0 {
		t.Fatal("JPY")
	}
	if d, ok := Decimals("CAD"); !ok || d != 2 {
		t.Fatal("CAD")
	}
	if _, ok := Decimals("XXX"); ok {
		t.Fatal("unknown currency accepted")
	}
}
