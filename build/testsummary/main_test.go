package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// summarize runs the tool on synthetic events and returns its Markdown,
// annotations and error.
func summarize(t *testing.T, events ...event) (md, ann string, err error) {
	t.Helper()
	var in, mdOut, annOut bytes.Buffer
	for _, e := range events {
		if err := json.NewEncoder(&in).Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	err = run(&in, "finex", &mdOut, &annOut)
	return mdOut.String(), annOut.String(), err
}

func out(pkg, test, text string) event {
	return event{Action: "output", Package: pkg, Test: test, Output: text}
}

func end(action, pkg, test string, elapsed float64) event {
	return event{Action: action, Package: pkg, Test: test, Elapsed: elapsed}
}

func mustContain(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("missing %q in:\n%s", w, got)
		}
	}
}

func TestPassWithAndWithoutCoverage(t *testing.T) {
	md, ann, err := summarize(t,
		out("finex/internal/a", "TestOne", "=== RUN TestOne\n"),
		end("pass", "finex/internal/a", "TestOne", 0),
		out("finex/internal/a", "", "coverage: 80.0% of statements\n"),
		end("pass", "finex/internal/a", "", 0.5),
		end("pass", "finex/internal/b", "TestTwo", 0),
		end("pass", "finex/internal/b", "", 1.25),
		end("skip", "finex/cmd/none", "", 0), // no test files: no row
	)
	if err != nil || ann != "" {
		t.Fatalf("err=%v ann=%q", err, ann)
	}
	mustContain(t, md,
		"2 passed", "0 failed", "0 skipped", "2 packages", "mean coverage 80.0%",
		"| 🟢 | internal/a | 1 | 0 | 0 | 0.50s | 80.0% `████████░░` |",
		"| 🟢 | internal/b | 1 | 0 | 0 | 1.25s | — |")
	if strings.Contains(md, "cmd/none") {
		t.Errorf("package without tests got a row:\n%s", md)
	}
}

func TestSkipAndSubtests(t *testing.T) {
	md, _, err := summarize(t,
		end("run", "finex/p", "TestTable", 0),
		end("run", "finex/p", "TestTable/case", 0),
		end("pass", "finex/p", "TestTable/case", 0),
		end("pass", "finex/p", "TestTable", 0),
		end("skip", "finex/q", "TestSkipped", 0),
		end("pass", "finex/q", "", 0.1),
		end("pass", "finex/p", "", 0.1),
	)
	if err != nil {
		t.Fatal(err)
	}
	mustContain(t, md, "| 🟡 | q | 0 | 0 | 1 |", "- 🟢 TestTable\n  - 🟢 case")
}

func TestFailureAnnotatedWithFileAndLine(t *testing.T) {
	md, ann, err := summarize(t,
		out("finex/internal/x", "TestBad", "    x_test.go:12: got 1, want 2\n"),
		out("finex/internal/x", "TestBad", "--- FAIL: TestBad (0.00s)\n"),
		end("fail", "finex/internal/x", "TestBad", 0),
		end("fail", "finex/internal/x", "", 0.2),
	)
	if err == nil {
		t.Error("a failed test must give an error")
	}
	want := "::error file=internal/x/x_test.go,line=12,title=TestBad::x_test.go:12: got 1, want 2\n"
	if ann != want {
		t.Errorf("annotation = %q, want %q", ann, want)
	}
	mustContain(t, md, "| 🔴 | internal/x | 0 | 1 | 0 |", "<details>", "got 1, want 2")
}

func TestFailureWithoutLocationAndEscaping(t *testing.T) {
	md, ann, err := summarize(t,
		out("finex/x", "TestPanic", "panic: a < b && 100%\n"),
		out("finex/x", "TestPanic", "second line\n"),
		end("fail", "finex/x", "TestPanic", 0),
		end("fail", "finex/x", "", 0),
	)
	if err == nil {
		t.Error("a failed test must give an error")
	}
	if want := "::error title=TestPanic::panic: a < b && 100%25%0Asecond line\n"; ann != want {
		t.Errorf("annotation = %q, want %q", ann, want)
	}
	mustContain(t, md, "panic: a &lt; b &amp;&amp; 100%")
}

func TestBuildFailureFails(t *testing.T) {
	md, _, err := summarize(t,
		event{Action: "build-output", ImportPath: "finex/broken [finex/broken.test]", Output: "broken.go:3:1: syntax error\n"},
		end("fail", "finex/broken", "", 0),
		end("pass", "finex/ok", "TestOK", 0),
		end("pass", "finex/ok", "", 0),
	)
	if err == nil {
		t.Error("a failed package must give an error")
	}
	mustContain(t, md, "| 🔴 | broken | 0 | 1 | 0 |", "syntax error")
}

func TestBadInputFails(t *testing.T) {
	for name, in := range map[string]string{
		"empty":     "",
		"garbled":   "not json\n",
		"no tests":  `{"Action":"skip","Package":"finex/x"}` + "\n",
		"truncated": `{"Action":"pass","Pac`,
	} {
		var md, ann bytes.Buffer
		if err := run(strings.NewReader(in), "finex", &md, &ann); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
