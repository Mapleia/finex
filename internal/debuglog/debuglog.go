// Package debuglog is the opt-in diagnostic log: one file per app run, with
// amounts, quoted text and other statement data redacted before it is written.
package debuglog

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"
	"time"
)

const (
	filePrefix = "finex-"
	fileSuffix = ".log"
	keepOld    = 4 // plus this run's file = 5 on disk
)

// Log is safe for concurrent use. A nil *Log is valid and does nothing.
type Log struct {
	dir string

	mu      sync.Mutex
	enabled bool
	logger  *slog.Logger
}

// fileWriter opens, appends and closes on every line: nothing touches disk
// until the first write, and no handle stays open to block deleting the folder.
type fileWriter struct{ dir, name string }

func (w fileWriter) Write(p []byte) (int, error) {
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(filepath.Join(w.dir, w.name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return f.Write(p)
}

// New prunes old logs but creates nothing: the directory and file appear on
// the first Printf after logging is enabled.
func New(dir string, enabled bool) *Log {
	prune(dir)
	name := filePrefix + time.Now().Format("20060102-150405") + fileSuffix
	return &Log{
		dir:     dir,
		enabled: enabled,
		logger:  slog.New(slog.NewTextHandler(fileWriter{dir, name}, nil)),
	}
}

// SetEnabled turns logging on or off.
func (l *Log) SetEnabled(on bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.enabled = on
	l.mu.Unlock()
}

// Enabled reports whether Printf currently writes.
func (l *Log) Enabled() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.enabled
}

// Dir returns the folder the log files live in.
func (l *Log) Dir() string {
	if l == nil {
		return ""
	}
	return l.dir
}

// Printf writes one timestamped line. The format string is code and is kept
// as written. int and bool arguments pass through; every other argument is
// formatted with fmt.Sprint and redacted, so amounts, strings and errors
// never reach the file. Pass counts as int and use %s for the rest. A write
// failure drops the line: diagnostics must never break the app.
func (l *Log) Printf(format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.enabled {
		return
	}
	safe := make([]any, len(args))
	for i, a := range args {
		switch a.(type) {
		case int, bool:
			safe[i] = a
		default:
			safe[i] = Redact(fmt.Sprint(a))
		}
	}
	l.logger.Info(fmt.Sprintf(format, safe...))
}

// prune keeps the newest keepOld log files. Names embed the timestamp, so
// lexical order is chronological.
func prune(dir string) {
	files, _ := filepath.Glob(filepath.Join(dir, filePrefix+"*"+fileSuffix))
	slices.Sort(files)
	for len(files) > keepOld {
		os.Remove(files[0])
		files = files[1:]
	}
}

// redactRe matches, leftmost first, a double-quoted segment, an ISO date
// (kept as is) or a number with its sign or currency prefix.
var redactRe = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|\d{4}-\d{2}-\d{2}|[-−$]*\d+(?:[.,]\d+)*`)

// Redact replaces every double-quoted segment with "…" and every number
// with #. ISO dates stay readable; punctuation after a number is kept.
func Redact(s string) string {
	return redactRe.ReplaceAllStringFunc(s, func(m string) string {
		switch {
		case m[0] == '"':
			return `"…"`
		case len(m) == 10 && m[4] == '-' && m[7] == '-':
			return m
		}
		return "#"
	})
}
