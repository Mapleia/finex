// Package debuglog is the opt-in diagnostic log: one file per app run. Only
// values the program marks Safe are written; everything else is masked.
package debuglog

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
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

// fileWriter opens and closes the file on every line, so nothing touches disk
// before the first write and no handle blocks deleting the folder.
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

// safe is a value wrapped by Safe.
type safe struct{ v any }

// Safe marks program-chosen text or a number (a step name, parser ID, index
// or count) as fit for the log. Never wrap statement data, file names, wallet
// names, error text or paths.
//
// The constraint admits only text and integers, so an error, struct, slice,
// map or other composite fails to compile. That can't be unit-tested.
func Safe[T ~string | ~int | ~int64](v T) any { return safe{v} }

// Printf writes one timestamped line. The format string must be a program
// constant and is kept as written. A Safe argument is written as is, an error
// as its Go type only, and anything else as "…". A write failure
// drops the line.
func (l *Log) Printf(format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.enabled {
		return
	}
	out := make([]any, len(args))
	for i, a := range args {
		out[i] = "…"
		if s, ok := a.(safe); ok {
			out[i] = s.v
		}
		if _, ok := a.(error); ok {
			out[i] = fmt.Sprintf("%T", a)
		}
	}
	l.logger.Info(fmt.Sprintf(format, out...))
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
