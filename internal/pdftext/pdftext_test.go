package pdftext

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindOrder(t *testing.T) {
	dir := t.TempDir()
	envExe := filepath.Join(dir, "env.exe")
	if err := os.WriteFile(envExe, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	exeDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(exeDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	bundled := filepath.Join(exeDir, "bin", "pdftotext.exe")
	if err := os.WriteFile(bundled, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	got, err := Find(func(string) string { return envExe }, exeDir)
	if err != nil || got != envExe {
		t.Errorf("env set: got %q, %v; want %q", got, err, envExe)
	}
	got, err = Find(func(string) string { return "" }, exeDir)
	if err != nil || got != bundled {
		t.Errorf("env unset: got %q, %v; want %q", got, err, bundled)
	}
	if _, err = Find(func(string) string { return filepath.Join(dir, "missing.exe") }, exeDir); err == nil {
		t.Error("FINEX_PDFTOTEXT pointing nowhere: want an error")
	}
}

func TestExtractRealPDF(t *testing.T) {
	samples := os.Getenv("FINEX_PRIVATE_SAMPLES")
	if samples == "" {
		t.Skip("FINEX_PRIVATE_SAMPLES not set")
	}
	exe, err := Find(os.Getenv, "")
	if err != nil {
		t.Skip(err)
	}
	pdfs, _ := filepath.Glob(filepath.Join(samples, "rbcvisa", "*.pdf"))
	if len(pdfs) == 0 {
		t.Skip("no rbcvisa samples")
	}
	data, err := os.ReadFile(pdfs[0])
	if err != nil {
		t.Fatal(err)
	}

	text, err := Extract(exe)(context.Background(), data, "-raw")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "STATEMENT FROM") {
		t.Error(`text does not contain "STATEMENT FROM"`)
	}
}

func TestExtractBadPDFReportsError(t *testing.T) {
	exe, err := Find(os.Getenv, "")
	if err != nil {
		t.Skip(err)
	}
	if _, err := Extract(exe)(context.Background(), []byte("not a pdf"), "-raw"); err == nil {
		t.Error("want an error for non-PDF data")
	}
}

// A copy-protected PDF's refusal becomes one plain sentence; the tool's own
// message stays on the error. Other failures keep the tool's stderr.
func TestRunErrCopyProtected(t *testing.T) {
	exit := errors.New("exit status 3")
	stderr := "Permission Error: Copying of text from this document is not allowed."
	err := runErr("-table", exit, stderr)
	var cp *CopyProtectedError
	if !errors.As(err, &cp) || cp.Output != stderr {
		t.Fatalf("err = %#v, want a *CopyProtectedError keeping the output", err)
	}
	if !strings.HasPrefix(err.Error(), "This PDF doesn't allow copying its text") {
		t.Errorf("message %q", err.Error())
	}

	other := runErr("-raw", exit, "Syntax Error: Couldn't find trailer dictionary")
	if errors.As(other, &cp) || !strings.Contains(other.Error(), "Couldn't find trailer") {
		t.Errorf("other failure: %v", other)
	}
}
