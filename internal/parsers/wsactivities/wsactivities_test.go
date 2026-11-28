package wsactivities

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"finex/internal/money"
	"finex/internal/statement"
)

const csvHeader = "effective_date,account_type,activity_type,activity_sub_type,description,currency,net_cash_amount\n"

func load(t *testing.T, path string) statement.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return statement.NewFile(filepath.Base(path), data, nil)
}

func mustParse(t *testing.T, path string) []statement.Statement {
	t.Helper()
	stmts, err := Parser().Parse(load(t, path))
	if err != nil {
		t.Fatal(err)
	}
	return stmts
}

func sourceIDs(s statement.Statement) []string {
	var ids []string
	for _, tx := range s.Txns {
		ids = append(ids, tx.SourceID)
	}
	return ids
}

func TestParseMarch(t *testing.T) {
	f := load(t, "testdata/activities-export-2025-03-01.csv")
	if got := Parser().Detect(f); got != statement.Content {
		t.Fatalf("Detect = %v, want Content", got)
	}
	stmts, err := Parser().Parse(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(stmts) != 2 {
		t.Fatalf("got %d statements, want 2", len(stmts))
	}
	want := []struct {
		account string
		amounts []money.Minor
	}{
		{"RRSP", []money.Minor{120000}},
		{"TFSA", []money.Minor{50000, 50000, 50000}},
	}
	for i, s := range stmts {
		if s.Account != want[i].account {
			t.Errorf("statement %d account = %q, want %q", i, s.Account, want[i].account)
		}
		if s.Kind != statement.Investment || s.Currency != "CAD" || s.IDMethod != "content" {
			t.Errorf("statement %d = %q %q %q", i, s.Kind, s.Currency, s.IDMethod)
		}
		if s.Opening != nil || s.Closing != nil {
			t.Errorf("statement %d opening/closing = %v/%v, want nil", i, s.Opening, s.Closing)
		}
		var got []money.Minor
		for _, tx := range s.Txns {
			got = append(got, tx.Amount)
		}
		if !slices.Equal(got, want[i].amounts) {
			t.Errorf("statement %d amounts = %v, want %v", i, got, want[i].amounts)
		}
	}
	tfsa := stmts[1]
	if !tfsa.From.Equal(time.Date(2025, 1, 15, 0, 0, 0, 0, time.UTC)) || !tfsa.To.Equal(time.Date(2025, 2, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("TFSA period = %v..%v", tfsa.From, tfsa.To)
	}
	if tfsa.Txns[0].Description != "Deposit from SAMPLE BANK" {
		t.Errorf("description = %q", tfsa.Txns[0].Description)
	}
}

func TestRepeatedRowsGetDistinctSourceIDs(t *testing.T) {
	stmts := mustParse(t, "testdata/activities-export-2025-03-01.csv")
	want := []string{
		"TFSA|2025-01-15|50000|Deposit from SAMPLE BANK#1",
		"TFSA|2025-02-15|50000|Deposit from SAMPLE BANK#1",
		"TFSA|2025-02-15|50000|Deposit from SAMPLE BANK#2",
	}
	if got := sourceIDs(stmts[1]); !slices.Equal(got, want) {
		t.Errorf("TFSA SourceIDs = %q, want %q", got, want)
	}
}

func TestCumulativeExportKeepsSourceIDs(t *testing.T) {
	april := map[string]bool{}
	for _, s := range mustParse(t, "testdata/activities-export-2025-04-01.csv") {
		for _, id := range sourceIDs(s) {
			april[id] = true
		}
	}
	march := 0
	for _, s := range mustParse(t, "testdata/activities-export-2025-03-01.csv") {
		for _, id := range sourceIDs(s) {
			march++
			if !april[id] {
				t.Errorf("March SourceID %q missing from April", id)
			}
		}
	}
	if march == 0 || len(april) != march+1 {
		t.Errorf("April has %d SourceIDs, March %d; want exactly one new", len(april), march)
	}
}

func TestNoMoneyMovementGivesNoStatements(t *testing.T) {
	f := statement.NewFile("activities-export-2025-03-01.csv", []byte(csvHeader+
		"2025-01-20,TFSA,Trade,BUY,SAMPLE FUND,CAD,-480.00\n"), nil)
	stmts, err := Parser().Parse(f)
	if stmts != nil || err != nil {
		t.Errorf("Parse = %v, %v; want nil, nil", stmts, err)
	}
}

func TestParseErrors(t *testing.T) {
	for name, data := range map[string]string{
		"empty account_type": csvHeader + "2025-01-15,,MoneyMovement,EFT,Deposit,CAD,500.00\n",
		"unknown currency":   csvHeader + "2025-01-15,TFSA,MoneyMovement,EFT,Deposit,XXX,500.00\n",
		"empty amount":       csvHeader + "2025-01-15,TFSA,MoneyMovement,EFT,Deposit,CAD,\n",
		"bad date":           csvHeader + "15/01/2025,TFSA,MoneyMovement,EFT,Deposit,CAD,500.00\n",
		"no net_cash_amount": "effective_date,account_type,activity_type,activity_sub_type,description,currency\n" +
			"2025-01-15,TFSA,MoneyMovement,EFT,Deposit,CAD\n",
		"empty file": "",
	} {
		f := statement.NewFile("activities-export-2025-03-01.csv", []byte(data), nil)
		if _, err := Parser().Parse(f); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestDetect(t *testing.T) {
	f := load(t, "testdata/activities-export-2025-03-01.csv")
	f.Name = "renamed.csv"
	if got := Parser().Detect(f); got != statement.Content {
		t.Errorf("renamed file: Detect = %v, want Content", got)
	}
	bom := statement.NewFile("x.csv", append([]byte("\xef\xbb\xbf"), f.Data...), nil)
	if got := Parser().Detect(bom); got != statement.Content {
		t.Errorf("BOM file: Detect = %v, want Content", got)
	}
	if stmts, err := Parser().Parse(bom); err != nil || len(stmts) != 2 {
		t.Errorf("BOM file: Parse = %d statements, %v", len(stmts), err)
	}
	wise := statement.NewFile("statement_11111111_CAD_2024-01-01_2024-01-31.csv", []byte(
		`"TransferWise ID",Date,Amount,Currency,Description,"Running Balance"`+"\n"+
			"TRANSFER-1,01-01-2024,100.00,CAD,Received money from Sample Payer,100.00\n"), nil)
	if got := Parser().Detect(wise); got != statement.None {
		t.Errorf("Wise CSV: Detect = %v, want None", got)
	}
	named := statement.NewFile("activities-export-2025-03-01.csv", []byte("not,the,csvHeader\n"), nil)
	if got := Parser().Detect(named); got != statement.Name {
		t.Errorf("name only: Detect = %v, want Name", got)
	}
}

func TestRealStatements(t *testing.T) {
	dir := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if dir == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	paths, _ := filepath.Glob(filepath.Join(dir, "wsactivities", "*.csv"))
	if len(paths) == 0 {
		t.Skip("no wsactivities samples")
	}
	for _, path := range paths {
		name := filepath.Base(path)
		f := load(t, path)
		if c := Parser().Detect(f); c != statement.Content {
			t.Errorf("%s: detect %v, want Content", name, c)
		}
		stmts, err := Parser().Parse(f)
		if err != nil {
			t.Errorf("%s: parse failed", name) // the error text may quote rows
			continue
		}
		if len(stmts) == 0 {
			t.Errorf("%s: no statements", name)
		}
		seen := map[string]bool{}
		for _, s := range stmts {
			for _, tx := range s.Txns {
				if tx.SourceID == "" || seen[s.Account+"\x00"+tx.SourceID] {
					t.Errorf("%s: a SourceID is empty or repeated", name)
				}
				seen[s.Account+"\x00"+tx.SourceID] = true
			}
		}
		t.Logf("%s: ok", name)
	}
}
