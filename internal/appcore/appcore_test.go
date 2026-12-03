package appcore

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"finex/internal/debuglog"
	"finex/internal/ingest"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/pairing"
	"finex/internal/parsers"
	"finex/internal/statement"

	_ "modernc.org/sqlite"
)

type event struct {
	name string
	data any
}

// recorder collects emitted events.
type recorder struct {
	mu  sync.Mutex
	evs []event
}

func (r *recorder) emit(name string, data any) {
	r.mu.Lock()
	r.evs = append(r.evs, event{name, data})
	r.mu.Unlock()
}

func (r *recorder) all() []event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.evs)
}

// testConfig is newTestCore's default Config: a temp DataDir, a fixed clock,
// and a PDF fake that returns the rbcvisa apr.txt fixture for data starting
// with "%PDF" and fails on anything else, as pdftotext does. (Answering every
// input would let rbcvisa claim CSV files too.)
func testConfig(t *testing.T) Config {
	t.Helper()
	text, err := os.ReadFile(filepath.Join("..", "parsers", "rbcvisa", "testdata", "apr.txt"))
	if err != nil {
		t.Fatal(err)
	}
	return Config{
		DataDir: t.TempDir(),
		PDF: func(_ context.Context, data []byte, _ string) (string, error) {
			if !bytes.HasPrefix(data, []byte("%PDF")) {
				return "", errors.New("not a PDF")
			}
			return string(text), nil
		},
		Now: func() time.Time { return time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC) },
	}
}

// newTestCore returns a booted Core; opts may change the Config before New.
func newTestCore(t *testing.T, opts ...func(*Config)) (*Core, *recorder) {
	t.Helper()
	cfg := testConfig(t)
	for _, o := range opts {
		o(&cfg)
	}
	return bootTestCore(t, parsers.Registry(), cfg)
}

// restart closes c and returns a new booted Core on the same data folder and
// parsers, as when the app is opened again, once its list is read back.
func restart(t *testing.T, c *Core) *Core {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	n, _ := bootTestCore(t, c.reg, c.cfg)
	n.loading.Wait()
	return n
}

// bootTestCore returns a booted Core over reg and cfg, closed when the test ends.
func bootTestCore(t *testing.T, reg *statement.Registry, cfg Config) (*Core, *recorder) {
	t.Helper()
	rec := &recorder{}
	c := New(rec.emit, debuglog.New(filepath.Join(cfg.DataDir, "logs"), false), reg, cfg)
	t.Cleanup(func() { c.Close() })
	if s := c.Boot(); s.Error != "" {
		t.Fatalf("Boot: %s", s.Error)
	}
	return c, rec
}

// addTestAccount adds a to the core's ledger.
func addTestAccount(t *testing.T, c *Core, a ledger.Account) {
	t.Helper()
	if err := c.led.AddAccount(c.reg, a); err != nil {
		t.Fatal(err)
	}
}

// execSQL runs query on the core's database file through a second
// connection, for tests that break the schema or add triggers.
func execSQL(t *testing.T, c *Core, query string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(c.cfg.DataDir, "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query); err != nil {
		t.Fatal(err)
	}
}

// ingestFixture prepares and commits the file at path into the core's ledger.
func ingestFixture(t *testing.T, c *Core, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p := ingest.Prepare(c.reg, c.led, statement.NewFile(filepath.Base(path), data, c.pdf(context.Background())))
	if _, err := ingest.Commit(c.reg, c.led, p, c.cfg.Now()); err != nil {
		t.Fatal(err)
	}
}

// failingAuto stands in for pairing.Auto and fails.
func failingAuto(*ledger.Ledger, time.Time) (pairing.Result, error) {
	return pairing.Result{}, errors.New("boom")
}

// wantRolledBack runs write with pairing failing and fails the test unless
// write's error says nothing was saved and state reads the same before and
// after. It puts the real pairing back afterwards.
func wantRolledBack(t *testing.T, c *Core, state func() any, write func() error) {
	t.Helper()
	auto := c.auto
	c.auto = failingAuto
	defer func() { c.auto = auto }()
	before := state()
	err := write()
	if want := "Not saved: pairing couldn't finish: boom"; err == nil || !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error = %v, want it to start %q", err, want)
	}
	if after := state(); !reflect.DeepEqual(after, before) {
		t.Errorf("after the failed write: %+v; want unchanged: %+v", after, before)
	}
}

func TestBootLeavesCategoriesEmpty(t *testing.T) {
	c, _ := newTestCore(t)
	got, err := c.led.Categories()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("Categories() = %q, want none", got)
	}
}

func TestBootReportsNewerSchema(t *testing.T) {
	cfg := testConfig(t)
	db, err := sql.Open("sqlite", filepath.Join(cfg.DataDir, "finex.db"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	db.Close()

	c := New(func(string, any) {}, nil, parsers.Registry(), cfg)
	defer c.Close()
	s := c.Boot()
	if s.Error == "" {
		t.Fatal("Boot().Error is empty for a newer schema")
	}
	if err := c.SetDebugLog(true); err == nil || err.Error() != s.Error {
		t.Errorf("SetDebugLog after a failed Boot = %v, want %q", err, s.Error)
	}
}

// TestBootAfterClose: a Boot that follows Close opens no ledger, since
// nothing would close it.
func TestBootAfterClose(t *testing.T) {
	c := New(func(string, any) {}, nil, parsers.Registry(), testConfig(t))
	c.Close()
	if s := c.Boot(); s.Error != "The app is closing." || c.led != nil {
		t.Errorf("Boot after Close = %+v, ledger open %v; want the closing error and no ledger", s, c.led != nil)
	}
}

func TestDebugLogSetting(t *testing.T) {
	cfg := testConfig(t)
	cfg.Header = []string{"finex test"}
	logDir := filepath.Join(cfg.DataDir, "logs")
	c := New(func(string, any) {}, debuglog.New(logDir, false), parsers.Registry(), cfg)
	if s := c.Boot(); s.Error != "" || s.DebugLog {
		t.Fatalf("first Boot = %+v, want no error and DebugLog off", s)
	}
	if err := c.SetDebugLog(true); err != nil {
		t.Fatal(err)
	}
	if !c.Log.Enabled() {
		t.Error("SetDebugLog(true) left the log off")
	}
	if logs, _ := os.ReadDir(logDir); len(logs) == 0 {
		t.Error("turning the log on wrote no header")
	}
	c.Close()

	c2 := New(func(string, any) {}, debuglog.New(logDir, false), parsers.Registry(), cfg)
	defer c2.Close()
	if s := c2.Boot(); !s.DebugLog || !c2.Log.Enabled() {
		t.Errorf("second Boot = %+v, enabled %v; want DebugLog on", s, c2.Log.Enabled())
	}
}

func TestAmountText(t *testing.T) {
	for _, tc := range []struct {
		m    int64
		cur  string
		want string
	}{{-1234, "CAD", "-12.34"}, {-1000, "JPY", "-1000"}} {
		got, err := amountText(money.Minor(tc.m), tc.cur)
		if err != nil || got != tc.want {
			t.Errorf("amountText(%d, %s) = %q, %v; want %q", tc.m, tc.cur, got, err, tc.want)
		}
	}
	if _, err := amountText(100, "XXX"); err == nil {
		t.Error("amountText with an unknown currency: no error")
	}
}

// TestFixtureHelpersPDF checks the PDF fake feeds rbcvisa.
func TestFixtureHelpersPDF(t *testing.T) {
	c, _ := newTestCore(t)
	p := ingest.Prepare(c.reg, c.led, statement.NewFile("apr.pdf", []byte("%PDF-1.4"), c.pdf(context.Background())))
	if p.ParserID != "rbc-visa-pdf" {
		t.Errorf("ParserID = %q, Err %q, Unsupported %q; want rbc-visa-pdf", p.ParserID, p.Err, p.Unsupported)
	}
}

func TestSentence(t *testing.T) {
	got := sentence(errors.New("statement 1 has no account; pick one"))
	if want := "Statement 1 has no account; pick one."; got.Error() != want {
		t.Errorf("sentence = %q, want %q", got, want)
	}
}

// TestFixtureHelpers checks addTestAccount and ingestFixture store rows.
func TestFixtureHelpers(t *testing.T) {
	c, _ := newTestCore(t)
	addTestAccount(t, c, ledger.Account{ID: "wise-cad", Institution: "Wise", Kind: statement.Multicurrency,
		Formats: []string{"wise-balance-csv"}, Currency: "CAD", Wallet: "wise-cad", Match: "11111111"})
	ingestFixture(t, c, filepath.Join("..", "parsers", "wise", "testdata", "statement_11111111_CAD_2024-01-01_2024-01-31.csv"))
	txns, err := c.led.Txns("wise-cad")
	if err != nil {
		t.Fatal(err)
	}
	if len(txns) == 0 {
		t.Error("ingestFixture stored no rows")
	}
}

// TestAtomicNotSaved: a failure of the database comes back as Not saved with
// its own text, once; a refusal keeps its wording.
func TestAtomicNotSaved(t *testing.T) {
	c, _ := newTestCore(t)
	execSQL(t, c, "DROP TABLE settings")
	refusal := errors.New("That name is taken.")
	tests := []struct {
		name  string
		fn    func() error
		check func(error) bool
	}{
		{"refusal", func() error { return refusal }, func(err error) bool { return err == refusal }},
		{"storage failure", func() error { return c.led.SetSetting("k", "v") }, func(err error) bool {
			return strings.HasPrefix(err.Error(), "Not saved: the change couldn't be stored: ") &&
				strings.Contains(err.Error(), "no such table: settings")
		}},
		{"already not saved", func() error { return notSaved("pairing couldn't finish", c.led.SetSetting("k", "v")) }, func(err error) bool {
			return strings.HasPrefix(err.Error(), "Not saved: pairing couldn't finish: ") && strings.Count(err.Error(), "Not saved") == 1
		}},
	}
	for _, tc := range tests {
		if err := c.atomic(tc.fn); err == nil || !tc.check(err) {
			t.Errorf("%s: error = %v", tc.name, err)
		}
	}
}

// TestAtomicPanicRestoresLedger: a panic inside fn leaves c.led as it was.
func TestAtomicPanicRestoresLedger(t *testing.T) {
	c, _ := newTestCore(t)
	outer := c.led
	func() {
		defer func() { recover() }()
		c.atomic(func() error { panic("boom") })
	}()
	if c.led != outer {
		t.Error("c.led is still the transaction's ledger after a panic")
	}
	if err := c.led.SetSetting("k", "v"); err != nil {
		t.Errorf("the ledger is unusable after a panic: %v", err)
	}
}
