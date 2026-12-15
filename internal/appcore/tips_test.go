package appcore

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"testing"
)

func TestDismissTip(t *testing.T) {
	c, _ := newTestCore(t)
	if got, err := c.DismissedTips(); err != nil || len(got) != 0 {
		t.Fatalf("fresh DismissedTips = %v, %v; want none", got, err)
	}
	for _, id := range []string{"", "no-such-tip"} {
		if err := c.DismissTip(id); err == nil {
			t.Errorf("DismissTip(%q): no error", id)
		}
	}
	if got, _ := c.DismissedTips(); len(got) != 0 {
		t.Errorf("after refused ids DismissedTips = %v, want none", got)
	}

	for _, id := range []string{tipIDs[1], tipIDs[0], tipIDs[1]} { // the repeat adds nothing
		if err := c.DismissTip(id); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{tipIDs[1], tipIDs[0]}
	if got, err := c.DismissedTips(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("DismissedTips = %v, %v; want %v", got, err, want)
	}
	if got, err := restart(t, c).DismissedTips(); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("after reopen DismissedTips = %v, %v; want %v", got, err, want)
	}
}

func TestResetTips(t *testing.T) {
	c, _ := newTestCore(t)
	if err := c.DismissTip(tipIDs[0]); err != nil {
		t.Fatal(err)
	}
	if err := c.ResetTips(); err != nil {
		t.Fatal(err)
	}
	if got, err := restart(t, c).DismissedTips(); err != nil || len(got) != 0 {
		t.Errorf("after reset and reopen DismissedTips = %v, %v; want none", got, err)
	}
}

// TestTipIDsMatchThePage: every tip("id", …) in the page has an ID Go accepts,
// and Go lists no ID the page never uses.
func TestTipIDsMatchThePage(t *testing.T) {
	src := filepath.Join("..", "..", "cmd", "finex", "frontend", "src")
	files, err := filepath.Glob(filepath.Join(src, "*.ts"))
	if err != nil {
		t.Fatal(err)
	}
	use := regexp.MustCompile(`\btip\(\s*"([^"]+)"`)
	seen := map[string]bool{}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range use.FindAllStringSubmatch(string(text), -1) {
			seen[m[1]] = true
		}
	}
	var got []string
	for id := range seen {
		got = append(got, id)
	}
	want := append([]string(nil), tipIDs...)
	sort.Strings(got)
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tip IDs in the page = %v, Go's tipIDs = %v", got, want)
	}
}
