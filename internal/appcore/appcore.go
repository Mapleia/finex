// Package appcore is everything the page calls, with no Wails import. The
// page sends IDs and edits only; Go re-checks before it writes. View structs
// have no json tags, so the page reads fields by Go name.
package appcore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"finex/internal/debuglog"
	"finex/internal/ledger"
	"finex/internal/money"
	"finex/internal/pairing"
	"finex/internal/statement"
)

// Emit sends one event to the page. It must not block.
type Emit func(name string, data any)

// Config is what the desktop shell passes to New.
type Config struct {
	DataDir string                                                              // holds finex.db, backups\, logs\
	PDF     func(ctx context.Context, data []byte, mode string) (string, error) // nil: no pdftotext was found; ending ctx stops it
	Header  []string                                                            // first debug-log lines (version, Windows)
	Now     func() time.Time                                                    // nil: time.Now
}

// Core runs every page operation, one at a time.
type Core struct {
	Log *debuglog.Log

	mu   sync.Mutex
	ctx  context.Context // ends when Close starts, which stops the reads
	stop context.CancelFunc
	emit Emit
	cfg  Config
	reg  *statement.Registry
	led  *ledger.Ledger
	boot *BootState                                              // nil until Boot runs
	auto func(*ledger.Ledger, time.Time) (pairing.Result, error) // pairing.Auto with the shared-id formats; a test swaps it
	// setSetting is ledger.SetSetting, used by Start over; a test swaps it.
	setSetting func(l *ledger.Ledger, key, value string) error

	files         []*fileEntry              // the files screen's list, in drop order
	loading       sync.WaitGroup            // the reads running outside c.mu; Close waits for them
	slots         chan struct{}             // one per read running, at most maxExtract
	lastID        int                       // the last file entry ID handed out
	folder        *folderState              // the looks at the statement folder; never nil
	folderReading bool                      // the page shows that files from the folder are being read
	watching      chan struct{}             // closed when watchFolder ends; nil when it never started
	unwatched     bool                      // the folder isn't watched because the stored list couldn't be read, and the page doesn't know yet
	exports       map[string]*walletsExport // the last export build per account ID
}

// BootState is what the page needs before it shows any screen.
type BootState struct {
	Error     string // the ledger couldn't open; every screen is disabled
	PDFReader bool   // false: PDFs will fail; the page says how to fix it
	DebugLog  bool
	// HideCommitted drops a file from the Files list once it is committed.
	HideCommitted bool
}

const (
	debugLogKey      = "debug_log"
	hideCommittedKey = "hide_committed"
	exportFormatKey  = "export_format" // an export.Format ID; missing means Spendee
)

// New returns a Core; call Boot before anything else.
func New(emit Emit, log *debuglog.Log, reg *statement.Registry, cfg Config) *Core {
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	var shared []string // the formats whose rows pair by a shared id
	for _, p := range reg.All() {
		if p.SharedIDs {
			shared = append(shared, p.ID)
		}
	}
	auto := func(l *ledger.Ledger, now time.Time) (pairing.Result, error) { return pairing.Auto(l, shared, now) }
	ctx, stop := context.WithCancel(context.Background())
	return &Core{Log: log, ctx: ctx, stop: stop, emit: emit, cfg: cfg, reg: reg, auto: auto, setSetting: (*ledger.Ledger).SetSetting,
		slots: make(chan struct{}, maxExtract), folder: &folderState{restored: true}, exports: map[string]*walletsExport{}}
}

// Boot opens DataDir\finex.db on its first call and reads the debug-log
// setting. Later calls return the same state; a call after Close opens
// nothing. Once the ledger is open, the stored files list is listed as
// reading, and its files are read after Boot returns, as AddFiles reads them.
// The looks at the statement folder start too, unless the stored list can't be
// read.
func (c *Core) Boot() BootState {
	c.mu.Lock()
	if c.boot != nil {
		defer c.mu.Unlock()
		s := *c.boot
		s.DebugLog = c.Log.Enabled()
		return s
	}
	if c.ctx.Err() != nil { // closed: a ledger opened now would never be closed
		c.mu.Unlock()
		return BootState{Error: "The app is closing."}
	}
	s := c.firstBoot()
	if s.Error != "" {
		c.mu.Unlock()
		return s
	}
	jobs, ok := c.restoreFiles()
	if ok {
		c.watch()
	} else {
		c.unwatched = true // saving the folder's first arrival would overwrite the stored list
	}
	c.loading.Add(1)
	c.mu.Unlock()
	go func() {
		defer c.loading.Done()
		c.reread(jobs)
		c.load(jobs, false)
	}()
	return s
}

// firstBoot opens the ledger and applies the debug-log setting. The caller holds c.mu.
func (c *Core) firstBoot() BootState {
	s := BootState{PDFReader: c.cfg.PDF != nil}
	c.boot = &s
	if err := c.open(); err != nil {
		s.Error = c.fail("boot", err).Error()
		return s
	}
	v, err := c.led.Setting(debugLogKey)
	if err != nil {
		s.Error = c.fail("boot setting", err).Error()
		return s
	}
	s.DebugLog = v == "on"
	if v, err = c.led.Setting(hideCommittedKey); err != nil {
		s.Error = c.fail("boot setting", err).Error()
		return s
	}
	s.HideCommitted = v == "on"
	c.Log.SetEnabled(s.DebugLog)
	if s.DebugLog {
		c.header()
	}
	return s
}

func (c *Core) open() error {
	if err := os.MkdirAll(c.cfg.DataDir, 0o755); err != nil {
		return err
	}
	led, err := ledger.Open(filepath.Join(c.cfg.DataDir, "finex.db"))
	if err != nil {
		return err
	}
	c.led = led
	return nil
}

// ready returns the Boot error, if any. The caller holds c.mu.
func (c *Core) ready() error {
	switch {
	case c.boot == nil:
		return errors.New("The app hasn't started yet.")
	case c.boot.Error != "":
		return errors.New(c.boot.Error)
	case c.led == nil || c.ctx.Err() != nil:
		return errors.New("The app is closing.")
	}
	return nil
}

// SetDebugLog stores and applies the setting; turning it on writes Header.
func (c *Core) SetDebugLog(on bool) error {
	return callErr(c, "set debug log", func() error {
		v := ""
		if on {
			v = "on"
		}
		if err := c.led.SetSetting(debugLogKey, v); err != nil {
			return err
		}
		c.Log.SetEnabled(on)
		if on {
			c.header()
		}
		return nil
	})
}

func (c *Core) header() {
	for _, line := range c.cfg.Header {
		c.Log.Printf("%s", debuglog.Safe(line))
	}
}

// Close stops the reads in flight, which kills pdftotext, waits for them to
// end and closes the ledger. Their results are dropped. It doesn't wait for a
// look at the statement folder, which uses no ledger once the app is closing.
func (c *Core) Close() error {
	c.mu.Lock()
	c.stop() // under c.mu, so no read starts after it: ready refuses
	c.mu.Unlock()
	c.loading.Wait()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.led == nil {
		return nil
	}
	err := c.led.Close()
	c.led = nil
	return err
}

// fail logs err's type under step and returns the page's sentence for it.
func (c *Core) fail(step string, err error) error {
	c.Log.Printf("%s: %v", debuglog.Safe(step), err)
	return sentence(err)
}

// call runs fn under c.mu once the app is ready. An error from fn is logged
// under step and returned as the page's sentence, with fn's value dropped.
// Methods that wrap the error with their own text (notSaved), need a different
// log step per failure, or run outside the lock do it themselves; a refusal
// that is already a sentence passes through unchanged.
func call[T any](c *Core, step string, fn func() (T, error)) (T, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var zero T
	if err := c.ready(); err != nil {
		return zero, err
	}
	v, err := fn()
	if err != nil {
		return zero, c.fail(step, err)
	}
	return v, nil
}

// callErr is call for a method that returns only an error.
func callErr(c *Core, step string, fn func() error) error {
	_, err := call(c, step, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// sentence is err as the page shows it: first letter capitalised, ending
// with a full stop. Callers log through fail.
func sentence(err error) error {
	s := strings.TrimSpace(err.Error())
	if s == "" {
		return errors.New("Something went wrong.")
	}
	r, n := utf8.DecodeRuneInString(s)
	s = string(unicode.ToUpper(r)) + s[n:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return errors.New(s)
}

// currencyText returns a formatter for currency's decimal places.
func currencyText(currency string) (func(money.Minor) string, error) {
	d, err := money.DecimalsOf(currency)
	if err != nil {
		return nil, err
	}
	return func(m money.Minor) string { return money.Format(m, d) }, nil
}

// amountText formats m with currency's decimal places.
func amountText(m money.Minor, currency string) (string, error) {
	text, err := currencyText(currency)
	if err != nil {
		return "", err
	}
	return text(m), nil
}
