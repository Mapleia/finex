// Package pdftext finds and runs xpdf's pdftotext to turn PDF bytes into text.
package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"finex/internal/proc"
)

// Find locates the pdftotext executable. It tries, in order: the path in
// FINEX_PDFTOTEXT, bin\pdftotext.exe next to the app (exeDir), then PATH.
// getenv is os.Getenv in production.
func Find(getenv func(string) string, exeDir string) (string, error) {
	if p := getenv("FINEX_PDFTOTEXT"); p != "" {
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("FINEX_PDFTOTEXT: %w", err)
		}
		return p, nil
	}
	bundled := filepath.Join(exeDir, "bin", "pdftotext.exe")
	if _, err := os.Stat(bundled); err == nil {
		return bundled, nil
	}
	if p, err := exec.LookPath("pdftotext"); err == nil {
		return p, nil
	}
	return "", errors.New("pdftotext not found: set FINEX_PDFTOTEXT, or put it in bin/pdftotext.exe next to the app, or on PATH")
}

// Extract returns a function that runs the pdftotext at exe on PDF bytes and
// returns the text. mode is a pdftotext layout flag such as "-raw" or
// "-table". The text is UTF-8 with Unix line endings. Ending ctx kills
// pdftotext.
func Extract(exe string) func(ctx context.Context, data []byte, mode string) (string, error) {
	return func(ctx context.Context, data []byte, mode string) (string, error) {
		tmp, err := os.CreateTemp("", "finex-*.pdf")
		if err != nil {
			return "", err
		}
		defer os.Remove(tmp.Name())
		_, werr := tmp.Write(data)
		if cerr := tmp.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			return "", werr
		}

		cmd := exec.CommandContext(ctx, exe, "-enc", "UTF-8", "-eol", "unix", mode, tmp.Name(), "-")
		proc.Hide(cmd)
		var out, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &stderr
		if err := cmd.Run(); err != nil {
			return "", runErr(mode, err, stderr.String())
		}
		return out.String(), nil
	}
}

// copyRefusal is what pdftotext prints for a PDF whose permissions forbid
// copying its text.
const copyRefusal = "Copying of text from this document is not allowed"

// CopyProtectedError is the error for a PDF that pdftotext won't read because
// its permissions forbid copying text. Its message tells the user what to do.
type CopyProtectedError struct {
	Output string // pdftotext's own message
}

// Error returns the sentence shown to the user.
func (e *CopyProtectedError) Error() string {
	return "This PDF doesn't allow copying its text, so finex can't read it. Download the statement again, or save it with copying allowed."
}

// runErr turns a failed pdftotext run into an error: a copy refusal becomes a
// *CopyProtectedError, anything else carries the tool's stderr.
func runErr(mode string, err error, stderr string) error {
	stderr = strings.TrimSpace(stderr)
	if strings.Contains(stderr, copyRefusal) {
		return &CopyProtectedError{Output: stderr}
	}
	return fmt.Errorf("pdftotext %s: %w: %s", mode, err, stderr)
}
