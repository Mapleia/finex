// Command testsummary turns `go test -json -cover ./...` output into a GitHub
// step summary and error annotations:
//
//	go run ./build/testsummary gotest.json
//
// The Markdown is appended to the file named by GITHUB_STEP_SUMMARY, or written
// to stdout when that is unset. Annotations go to stdout. The exit status is
// non-zero when a test or package failed, when no tests ran, or when the input
// can't be read, so an empty or broken run can't pass.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// event is one test2json event (go help test; `go doc test2json`).
type event struct {
	Time       time.Time `json:",omitzero"`
	Action     string
	Package    string
	ImportPath string // set on build-output events, which have no Package
	Test       string
	Output     string
	Elapsed    float64
}

type test struct {
	name   string
	status string // pass, fail or skip
	output strings.Builder
}

type pkg struct {
	path    string
	tests   []*test // in order of first appearance
	byName  map[string]*test
	output  strings.Builder // package-level output, including build errors
	status  string          // the package's pass, fail or skip
	elapsed float64
	cover   float64
	covered bool
}

var (
	coverRE = regexp.MustCompile(`coverage: (\d+(?:\.\d+)?)% of statements`)
	// locRE matches the "file.go:N: message" lines that t.Error and t.Log print.
	locRE = regexp.MustCompile(`(?m)^\s*([^\s:]+\.go):(\d+): `)
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: testsummary <go-test-json-file>")
		os.Exit(2)
	}
	if err := runFile(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, "testsummary:", err)
		os.Exit(1)
	}
}

// runFile summarizes the test2json file at name into the step summary.
func runFile(name string) error {
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	gomod, err := os.ReadFile("go.mod")
	if err != nil {
		return err
	}
	var md io.Writer = os.Stdout
	if s := os.Getenv("GITHUB_STEP_SUMMARY"); s != "" {
		f, err := os.OpenFile(s, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err != nil {
			return err
		}
		defer f.Close()
		md = f
	}
	m := regexp.MustCompile(`(?m)^module\s+(\S+)`).FindSubmatch(gomod)
	if m == nil {
		return errors.New("go.mod has no module line")
	}
	return run(in, string(m[1]), md, os.Stdout)
}

// run reads test2json events from in, writes the Markdown summary to md and the
// annotations to ann, and returns an error when the run failed or can't be
// trusted. md and ann stay empty when the input is unusable.
func run(in io.Reader, module string, md, ann io.Writer) error {
	pkgs, err := parse(in)
	if err != nil {
		return err
	}
	if len(pkgs) == 0 {
		return errors.New("no test events")
	}
	var b strings.Builder
	failed := render(&b, pkgs, module, ann)
	if _, err := io.WriteString(md, b.String()); err != nil {
		return err
	}
	if failed {
		return errors.New("tests failed")
	}
	return nil
}

// parse groups the events by package and returns the packages that have tests
// or failed, sorted by path. It rejects input that isn't test2json.
func parse(in io.Reader) ([]*pkg, error) {
	byPath := map[string]*pkg{}
	dec := json.NewDecoder(in)
	for {
		var e event
		if err := dec.Decode(&e); err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("reading test2json: %w", err)
		}
		name := e.Package
		if name == "" {
			name, _, _ = strings.Cut(e.ImportPath, " [") // build errors name only the import path, with a " [pkg.test]" suffix
		}
		if name == "" {
			continue
		}
		p := byPath[name]
		if p == nil {
			p = &pkg{path: name, byName: map[string]*test{}}
			byPath[name] = p
		}
		if e.Test == "" {
			p.packageEvent(e)
			continue
		}
		t := p.byName[e.Test]
		if t == nil {
			t = &test{name: e.Test}
			p.byName[e.Test] = t
			p.tests = append(p.tests, t)
		}
		switch e.Action {
		case "output":
			t.output.WriteString(e.Output)
		case "pass", "fail", "skip":
			t.status = e.Action
		}
	}
	var pkgs []*pkg
	for _, p := range byPath {
		// A test with no result was cut off by a crash or timeout.
		for _, t := range p.tests {
			if t.status == "" && p.status == "fail" {
				t.status = "fail"
			}
		}
		if len(p.tests) > 0 || p.status == "fail" {
			pkgs = append(pkgs, p)
		}
	}
	slices.SortFunc(pkgs, func(a, b *pkg) int { return strings.Compare(a.path, b.path) })
	return pkgs, nil
}

// packageEvent records an event that has no test name.
func (p *pkg) packageEvent(e event) {
	switch e.Action {
	case "output", "build-output":
		p.output.WriteString(e.Output)
		if m := coverRE.FindStringSubmatch(e.Output); m != nil {
			p.cover, _ = strconv.ParseFloat(m[1], 64)
			p.covered = true
		}
	case "pass", "fail", "skip":
		p.status = e.Action
		p.elapsed = e.Elapsed
	}
}

// counts returns the passed, failed and skipped tests of p. A package that
// failed without a failing test (a build error, a crash in TestMain) counts one
// failure, so the red row always shows a failure.
func (p *pkg) counts() (pass, fail, skip int) {
	for _, t := range p.tests {
		switch t.status {
		case "pass":
			pass++
		case "fail":
			fail++
		case "skip":
			skip++
		}
	}
	if p.status == "fail" && fail == 0 {
		fail = 1
	}
	return
}

// leafFailures returns the failed tests that have no failed subtest: a parent
// only repeats its child's failure.
func (p *pkg) leafFailures() []*test {
	var out []*test
	for _, t := range p.tests {
		if t.status != "fail" {
			continue
		}
		leaf := true
		for _, u := range p.tests {
			if u.status == "fail" && strings.HasPrefix(u.name, t.name+"/") {
				leaf = false
				break
			}
		}
		if leaf {
			out = append(out, t)
		}
	}
	return out
}

// shown is the test's output without the "=== RUN" and "--- FAIL" bookkeeping.
func (t *test) shown() string {
	var keep []string
	for _, l := range strings.SplitAfter(t.output.String(), "\n") {
		if s := strings.TrimSpace(l); !strings.HasPrefix(s, "=== ") && !strings.HasPrefix(s, "--- ") {
			keep = append(keep, l)
		}
	}
	return strings.TrimSpace(strings.Join(keep, ""))
}

// render writes the summary of pkgs to b and the annotations to ann. It
// reports whether anything failed or no test ran.
func render(b *strings.Builder, pkgs []*pkg, module string, ann io.Writer) (failed bool) {
	var pass, fail, skip, covN int
	var covSum float64
	rows := &strings.Builder{}
	details := &strings.Builder{}
	for _, p := range pkgs {
		ps, pf, pk := p.counts()
		pass, fail, skip = pass+ps, fail+pf, skip+pk
		cover := "—"
		if p.covered {
			covN++
			covSum += p.cover
			cover = fmt.Sprintf("%.1f%% `%s`", p.cover, bar(p.cover))
		}
		name := rel(p.path, module)
		fmt.Fprintf(rows, "| %s | %s | %d | %d | %d | %.2fs | %s |\n",
			status(ps, pf, pk), name, ps, pf, pk, p.elapsed, cover)
		packageDetails(details, p, name, module, ann)
	}
	fmt.Fprintf(b, "## Go tests: 🟢 %d passed, 🔴 %d failed, 🟡 %d skipped, %d packages, ", pass, fail, skip, len(pkgs))
	if covN > 0 {
		fmt.Fprintf(b, "mean coverage %.1f%%\n\n", covSum/float64(covN))
	} else {
		b.WriteString("no coverage\n\n")
	}
	b.WriteString("| | Package | Passed | Failed | Skipped | Time | Coverage |\n|---|---|---:|---:|---:|---:|---|\n")
	b.WriteString(rows.String())
	b.WriteString("\n")
	b.WriteString(details.String())
	return fail > 0 || pass+skip == 0
}

// status is the row emoji: red on any failure, yellow when only skips ran.
func status(pass, fail, skip int) string {
	switch {
	case fail > 0:
		return "🔴"
	case pass == 0 && skip > 0:
		return "🟡"
	}
	return "🟢"
}

// bar draws pct as ten cells.
func bar(pct float64) string {
	n := min(max(int(pct/10+0.5), 0), 10)
	return strings.Repeat("█", n) + strings.Repeat("░", 10-n)
}

// rel is the package path relative to the module, "." for the root package.
func rel(pkgPath, module string) string {
	if pkgPath == module {
		return "."
	}
	return strings.TrimPrefix(pkgPath, module+"/")
}

// packageDetails writes p's folded test list and failed-test output to b and
// the failed tests' annotations to ann.
func packageDetails(b *strings.Builder, p *pkg, name, module string, ann io.Writer) {
	if len(p.tests) > 0 {
		fmt.Fprintf(b, "<details><summary>%s</summary>\n\n", html.EscapeString(name))
		for _, t := range p.tests {
			emoji := map[string]string{"pass": "🟢", "fail": "🔴", "skip": "🟡"}[t.status]
			depth := strings.Count(t.name, "/")
			fmt.Fprintf(b, "%s- %s %s\n", strings.Repeat("  ", depth), emoji, html.EscapeString(path.Base(t.name)))
		}
		b.WriteString("\n</details>\n\n")
	}

	failures := p.leafFailures()
	if len(failures) == 0 && p.status == "fail" {
		// A build error or crash has no failed test; show the package output.
		fmt.Fprintf(b, "<details><summary>Output of %s</summary>\n\n<pre>%s</pre>\n</details>\n\n",
			html.EscapeString(name), html.EscapeString(strings.TrimSpace(p.output.String())))
		fmt.Fprintf(ann, "::error title=%s::%s\n", escapeProp("Package "+name), escapeData(strings.TrimSpace(p.output.String())))
		return
	}
	if len(failures) == 0 {
		return
	}
	fmt.Fprintf(b, "<details><summary>Failed tests in %s</summary>\n\n", html.EscapeString(name))
	for _, t := range failures {
		msg := t.shown()
		fmt.Fprintf(b, "<b>%s</b>\n<pre>%s</pre>\n", html.EscapeString(t.name), html.EscapeString(msg))
		annotate(ann, p, t, msg, module)
	}
	b.WriteString("</details>\n\n")
}

// annotate prints a GitHub error annotation for the failed test t. It points at
// the first file:line in the output, when there is one.
func annotate(w io.Writer, p *pkg, t *test, msg, module string) {
	props := "title=" + escapeProp(t.name)
	if m := locRE.FindStringSubmatch(msg); m != nil {
		file := path.Join(rel(p.path, module), m[1])
		props = "file=" + escapeProp(file) + ",line=" + m[2] + "," + props
	}
	fmt.Fprintf(w, "::error %s::%s\n", props, escapeData(msg))
}

// escapeData escapes an annotation message as GitHub requires.
func escapeData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// escapeProp escapes an annotation property value.
func escapeProp(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}
