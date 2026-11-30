package money

import (
	"slices"
	"testing"
)

func TestCurrenciesSorted(t *testing.T) {
	got := Currencies()
	if len(got) != 17 || !slices.IsSorted(got) || !slices.Contains(got, "CAD") || !slices.Contains(got, "JPY") {
		t.Errorf("Currencies() = %q", got)
	}
}

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in   string
		dec  int
		want Minor
		err  bool
	}{
		{"6.19", 2, 619, false}, {"$1,234.56", 2, 123456, false},
		{"-$27.94", 2, -2794, false}, {"- $5.00", 2, -500, false},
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
	cases := map[string]string{Format(-2794, 2): "-27.94", Format(5, 2): "0.05", Format(-5, 2): "-0.05", Format(1000, 0): "1000", Format(0, 2): "0.00"}
	for got, want := range cases {
		if got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}

func TestDecimals(t *testing.T) {
	for code, want := range map[string]int{
		"CAD": 2, "USD": 2, "MYR": 2, "SGD": 2, "EUR": 2, "GBP": 2, "AUD": 2, "NZD": 2,
		"HKD": 2, "CHF": 2, "CNY": 2, "THB": 2, "IDR": 2, "PHP": 2,
		"JPY": 0, "KRW": 0, "VND": 0,
	} {
		if d, ok := Decimals(code); !ok || d != want {
			t.Errorf("Decimals(%s) = %d,%v want %d", code, d, ok, want)
		}
	}
	if _, ok := Decimals("XXX"); ok {
		t.Fatal("unknown currency accepted")
	}
}

func TestDecimalsOf(t *testing.T) {
	if d, err := DecimalsOf("JPY"); d != 0 || err != nil {
		t.Errorf("DecimalsOf(JPY) = %d, %v", d, err)
	}
	if _, err := DecimalsOf("XYZ"); err == nil || err.Error() != `unsupported currency "XYZ"` {
		t.Errorf("DecimalsOf(XYZ) err = %v", err)
	}
	if _, err := DecimalsOf(""); err == nil {
		t.Error("DecimalsOf(\"\") gave no error")
	}
}

func TestOwed(t *testing.T) {
	got, err := Owed("$1,234.56", 2)
	if err != nil || got == nil || *got != -123456 {
		t.Errorf("Owed = %v, %v", got, err)
	}
	if got, err := Owed("-$5.00", 2); err != nil || *got != 500 {
		t.Errorf("Owed(credit) = %v, %v", got, err)
	}
	if got, err := Owed("abc", 2); err == nil || got != nil {
		t.Errorf("Owed(abc) = %v, %v", got, err)
	}
}

func TestPtr(t *testing.T) {
	m := Minor(7)
	p := m.Ptr()
	m = 8
	if *p != 7 {
		t.Errorf("*Ptr() = %d, want a copy holding 7", *p)
	}
}
