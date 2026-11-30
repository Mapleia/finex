// Package money holds amounts as integer minor units (cents, sen, yen) and
// converts them to and from the decimal text found on statements and in CSV
// files. Floats are never used, so amounts add up exactly.
package money

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// Minor is an amount in the smallest unit of its currency, such as cents.
// The currency's decimal places are not stored; callers pass them to Parse
// and Format.
type Minor int64

// currencyDecimals maps each supported currency to its number of decimal places.
var currencyDecimals = map[string]int{
	"CAD": 2, "USD": 2, "MYR": 2, "SGD": 2, "EUR": 2, "GBP": 2, "AUD": 2,
	"NZD": 2, "HKD": 2, "CHF": 2, "CNY": 2, "THB": 2, "IDR": 2, "PHP": 2,
	"JPY": 0, "KRW": 0, "VND": 0,
}

// Decimals returns the number of decimal places of a currency code, and false
// if the currency is not supported.
func Decimals(currency string) (int, bool) {
	d, ok := currencyDecimals[currency]
	return d, ok
}

// DecimalsOf returns the number of decimal places of a currency code, and an
// error naming the code if the currency is not supported.
func DecimalsOf(currency string) (int, error) {
	d, ok := currencyDecimals[currency]
	if !ok {
		return 0, fmt.Errorf("unsupported currency %q", currency)
	}
	return d, nil
}

// Ptr returns a pointer to a copy of m.
func (m Minor) Ptr() *Minor { return &m }

// Owed parses a printed card balance and negates it: an owed balance is money
// out of the wallet.
func Owed(s string, decimals int) (*Minor, error) {
	v, err := Parse(s, decimals)
	if err != nil {
		return nil, err
	}
	return (-v).Ptr(), nil
}

// Currencies returns every supported currency code, sorted.
func Currencies() []string {
	return slices.Sorted(maps.Keys(currencyDecimals))
}

// Parse reads an amount such as "$1,234.56" or "- $5.00" into minor units.
// Spaces, "$" and "," are ignored; one leading "-" negates. Short decimals are
// padded ("1.5" is 150); extra decimals must be zeros ("1000.00" is valid yen,
// "12.345" is not valid with two decimals).
func Parse(s string, decimals int) (Minor, error) {
	text := strings.NewReplacer(" ", "", "$", "", ",", "").Replace(s)
	negative := strings.HasPrefix(text, "-")
	text = strings.TrimPrefix(text, "-")

	whole, frac, _ := strings.Cut(text, ".")
	digits := whole + frac
	if digits == "" {
		return 0, fmt.Errorf("money: no digits in %q", s)
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("money: invalid amount %q", s)
		}
	}

	if len(frac) > decimals {
		if strings.Trim(frac[decimals:], "0") != "" {
			return 0, fmt.Errorf("money: %q has more than %d decimals", s, decimals)
		}
		frac = frac[:decimals]
	}
	frac += strings.Repeat("0", decimals-len(frac))

	var total int64
	for _, r := range whole + frac {
		digit := int64(r - '0')
		if total > (math.MaxInt64-digit)/10 {
			return 0, errors.New("money: amount too large: " + s)
		}
		total = total*10 + digit
	}
	if negative {
		total = -total
	}
	return Minor(total), nil
}

// Format writes m as plain decimal text with exactly the given number of
// decimals and no currency symbol or thousands separators, for example
// Format(-2794, 2) is "-27.94".
func Format(m Minor, decimals int) string {
	sign := ""
	abs := uint64(m)
	if m < 0 {
		sign = "-"
		abs = -abs
	}
	text := fmt.Sprint(abs)
	if decimals == 0 {
		return sign + text
	}
	if len(text) <= decimals {
		text = strings.Repeat("0", decimals-len(text)+1) + text
	}
	cut := len(text) - decimals
	return sign + text[:cut] + "." + text[cut:]
}
