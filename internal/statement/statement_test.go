package statement

import (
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
	if in, out := (Statement{}).Flow(); in != 0 || out != 0 {
		t.Errorf("empty Flow() = %d, %d", in, out)
	}
}

func TestIsPDF(t *testing.T) {
	if !(File{Data: []byte("%PDF-1.7\n")}).IsPDF() {
		t.Error("PDF header not seen")
	}
	for _, data := range []string{"", "%PDF", "x%PDF-1.7", "Date,Amount\n"} {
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
