package statement

import (
	"strings"
	"testing"

	"finex/internal/money"
)

func TestFlow(t *testing.T) {
	st := Statement{Txns: []Txn{{Amount: 500}, {Amount: -200}, {Amount: 0}, {Amount: 100}, {Amount: -50}}}
	in, out := st.Flow()
	if in != 600 || out != -250 {
		t.Errorf("Flow() = %d, %d, want 600, -250", in, out)
	}
	if got := st.RowsSum(); got != 350 {
		t.Errorf("RowsSum() = %d, want 350", got)
	}
}

func TestIsPDF(t *testing.T) {
	if !(File{Data: []byte("%PDF-1.7\n")}).IsPDF() {
		t.Error("PDF header not seen")
	}
	for _, data := range []string{"%PDF", "x%PDF-1.7"} { // the dash is part of the header
		if (File{Data: []byte(data)}).IsPDF() {
			t.Errorf("IsPDF(%q) = true", data)
		}
	}
}

func TestSetForeign(t *testing.T) {
	var tx Txn
	tx.SetForeign("USD", money.Minor(11500), ".7335")
	if tx.ForeignCurrency != "USD" || tx.ForeignAmount != 11500 || tx.Rate != "0.7335" {
		t.Errorf("got %+v", tx)
	}
	tx.SetForeign("USD", 1, "1.3633")
	if tx.Rate != "1.3633" {
		t.Errorf("Rate = %q", tx.Rate)
	}
}

func TestCSV(t *testing.T) {
	f := File{Data: []byte(UTF8BOM + "Date,Amount\n2024-01-02,1.00\n")}
	r, col, err := f.CSV("Amount")
	if err != nil {
		t.Fatal(err)
	}
	if col["Date"] != 0 || col["Amount"] != 1 {
		t.Errorf("col = %v, want Date 0, Amount 1", col)
	}
	if rec, err := r.Read(); err != nil || rec[1] != "1.00" {
		t.Errorf("first row = %q, %v", rec, err)
	}
	if _, _, err := f.CSV("Balance"); err == nil || !strings.Contains(err.Error(), `column "Balance" not found`) {
		t.Errorf("missing column: err = %v", err)
	}
	if _, _, err := (File{}).CSV(); err == nil || !strings.Contains(err.Error(), "reading header") {
		t.Errorf("empty file: err = %v", err)
	}
}
