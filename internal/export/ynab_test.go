package export

import (
	"bytes"
	"testing"
)

func TestYNABWrite(t *testing.T) {
	rows := []Row{
		{Date: day(2026, 1, 5), Amount: -1234, Payee: "Coffee", Category: "Food", Labels: []string{"a"}},
		{Date: day(2026, 1, 6), Amount: 50000, Payee: "PAYROLL"},
		{Date: day(2026, 1, 7), Amount: 0, Payee: "FEE WAIVED"},
		{Date: day(2026, 1, 8), Amount: -35000, Note: "Transfer to Sample Visa"},
		{Date: day(2026, 1, 9), Amount: -628, Payee: "Sample Kedai", Note: "(MYR 20.00 @ 0.314000)"},
	}
	var buf bytes.Buffer
	if err := YNAB.Write(&buf, rows, 2); err != nil {
		t.Fatal(err)
	}
	want := "Date,Payee,Memo,Outflow,Inflow\n" +
		"2026-01-05,Coffee,,12.34,\n" +
		"2026-01-06,PAYROLL,,,500.00\n" +
		"2026-01-07,FEE WAIVED,,,0.00\n" +
		"2026-01-08,,Transfer to Sample Visa,350.00,\n" +
		"2026-01-09,Sample Kedai,(MYR 20.00 @ 0.314000),6.28,\n"
	if got := buf.String(); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestYNABAmounts(t *testing.T) {
	var buf bytes.Buffer
	if err := YNAB.Write(&buf, []Row{{Date: day(2026, 1, 5), Amount: -1200, Payee: "RAMEN"}}, 0); err != nil {
		t.Fatal(err)
	}
	if got, want := buf.String(), "Date,Payee,Memo,Outflow,Inflow\n2026-01-05,RAMEN,,1200,\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
