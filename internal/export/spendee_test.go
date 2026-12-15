package export

import (
	"bytes"
	"strings"
	"testing"
)

func TestSpendeeWriteExact(t *testing.T) {
	rows := []Row{
		{Date: day(2026, 11, 2), Amount: 100000, Category: "Salary", Labels: []string{"Acme"}, Payee: "PAYROLL ACME"},
		{Date: day(2026, 11, 5), Amount: -123, Category: "Food & Drink", Labels: []string{"Maple Life", "Coffee"}, Payee: "SHOP"},
	}
	var buf bytes.Buffer
	if err := Spendee.Write(&buf, rows, 2); err != nil {
		t.Fatal(err)
	}
	want := "Date,Type,Category,Amount,Labels,Note\n" +
		"2026/11/02,Income,Salary,1000.00,Acme,PAYROLL ACME\n" +
		"2026/11/05,Expense,Food & Drink,-1.23,\"Maple Life,Coffee\",SHOP\n"
	if got := buf.String(); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestSpendeeWriteJPY(t *testing.T) {
	var buf bytes.Buffer
	if err := Spendee.Write(&buf, []Row{{Date: day(2026, 11, 2), Amount: -1000, Category: "Food", Payee: "RAMEN"}}, 0); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "\n2026/11/02,Expense,Food,-1000,,RAMEN\n") {
		t.Fatalf("got %q", buf.String())
	}
}

func TestSpendeeWriteRejectsCommaLabel(t *testing.T) {
	var buf bytes.Buffer
	err := Spendee.Write(&buf, []Row{{Date: day(2026, 11, 2), Amount: -1, Category: "Food", Labels: []string{"a,b"}}}, 2)
	if err == nil || !strings.Contains(err.Error(), `"a,b"`) {
		t.Fatalf("err = %v, want one naming the label", err)
	}
}
