package export

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"finex/internal/ledger"
	"finex/internal/ledger/ledgertest"
	"finex/internal/statement"
)

const sheetHeader = "Date,Account,Wallet,Description,Category,Labels,Amount,Currency,Transfer with,Checked,Note"

// sheet runs Sheet and returns its text without the BOM, and the row count.
func sheet(t *testing.T, led *ledger.Ledger) (string, int) {
	t.Helper()
	var buf bytes.Buffer
	n, err := Sheet(led, &buf)
	if err != nil {
		t.Fatal(err)
	}
	text, ok := strings.CutPrefix(buf.String(), "\xef\xbb\xbf")
	if !ok {
		t.Fatalf("no BOM: %q", buf.String())
	}
	return text, n
}

func TestSheet(t *testing.T) {
	led := xferLedger(t)
	pairChqVisa(t, led, "PAYMENT SAMPLE VISA", "")
	ledgertest.SetCategory(t, led, xferRow(t, led, "chq", day(2024, 6, 11), -500, "SAMPLE CAFE"), "Coffee", "a", "b")
	// A visa statement that closes away from its rows blocks visa.
	st := statement.Statement{Currency: "CAD", Kind: statement.Credit, From: day(2024, 6, 12), To: day(2024, 6, 12),
		Opening: minor(35000), Closing: minor(999), Txns: []statement.Txn{{Date: day(2024, 6, 12), Amount: -100, Description: "SAMPLE FEE"}}}
	if _, err := led.Ingest(ledger.FileRecord{SHA: "sheet-visa", Name: "sheet-visa.csv", ParserID: "sample-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: "visa", IDMethod: "content", St: st}}); err != nil {
		t.Fatal(err)
	}

	mirror(t, led, xferRow(t, led, "chq", day(2024, 6, 13), -2500, "SAMPLE GIC BUY"))
	// A chq statement whose closing the rows add up to: chq is checked. gic has
	// no statements, so nothing was checked and it reads "no".
	if _, err := led.Ingest(ledger.FileRecord{SHA: "sheet-chq", Name: "sheet-chq.csv", ParserID: "sample-csv", IngestedAt: now},
		[]ledger.StatementRecord{{AccountID: "chq", IDMethod: "content", St: statement.Statement{Currency: "CAD", Kind: statement.Chequing,
			From: day(2024, 6, 14), To: day(2024, 6, 14), Closing: minor(-38000)}}}); err != nil {
		t.Fatal(err)
	}

	got, n := sheet(t, led)
	want := sheetHeader + "\n" +
		"2024-06-10,chq,Sample Chequing,PAYMENT SAMPLE VISA,Transfer,,-350.00,CAD,Sample Visa,yes,\n" +
		"2024-06-11,chq,Sample Chequing,SAMPLE CAFE,Coffee,\"a, b\",-5.00,CAD,,yes,\n" +
		"2024-06-11,visa,Sample Visa,,Transfer,,350.00,CAD,Sample Chequing,no,Transfer from Sample Chequing\n" +
		"2024-06-12,visa,Sample Visa,SAMPLE FEE,,,-1.00,CAD,,no,\n" +
		"2024-06-13,chq,Sample Chequing,SAMPLE GIC BUY,Transfer,,-25.00,CAD,Sample GIC,yes,\n" +
		"2024-06-13,gic,Sample GIC,SAMPLE GIC BUY,Transfer,,25.00,CAD,Sample Chequing,no,\n"
	if got != want || n != 6 {
		t.Fatalf("rows %d, got\n%s\nwant 6 and\n%s", n, got, want)
	}
}

func TestSheetEmpty(t *testing.T) {
	if got, n := sheet(t, xferLedger(t)); got != sheetHeader+"\n" || n != 0 {
		t.Fatalf("rows %d, got %q", n, got)
	}
}

func TestSheetFormulaCells(t *testing.T) {
	led := xferLedger(t)
	xferRow(t, led, "chq", day(2024, 6, 10), -500, "=SUM(A1)")
	got, _ := sheet(t, led)
	// The statement prints no closing, so nothing was checked.
	if want := "\n2024-06-10,chq,Sample Chequing,'=SUM(A1),,,-5.00,CAD,,no,\n"; !strings.HasSuffix(got, want) {
		t.Fatalf("got\n%s\nwant it to end with %q", got, want)
	}
}

func TestSheetWritesNothing(t *testing.T) {
	led := xferLedger(t)
	exported := xferRow(t, led, "chq", day(2024, 6, 1), -700, "SAMPLE OLD")
	if _, err := led.ConfirmBatch("chq", []int64{exported}, nil, day(2024, 6, 1), now); err != nil {
		t.Fatal(err)
	}
	if err := led.Hold([]int64{xferRow(t, led, "chq", day(2024, 6, 2), -800, "SAMPLE HELD")}); err != nil {
		t.Fatal(err)
	}
	before := ledgertest.Txns(t, led, "chq")
	if !before[0].Held && !before[1].Held || before[0].BatchID == 0 && before[1].BatchID == 0 {
		t.Fatalf("setup: want one exported and one held row, got %+v", before)
	}
	if _, n := sheet(t, led); n != 2 {
		t.Fatalf("Sheet wrote %d rows, want the exported and the held one", n)
	}
	if after := ledgertest.Txns(t, led, "chq"); !reflect.DeepEqual(before, after) {
		t.Fatalf("rows changed:\nbefore %+v\nafter  %+v", before, after)
	}
}
