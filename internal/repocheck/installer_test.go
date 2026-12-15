package repocheck

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

// TestUninstallRemovesDataButNotOnUpgrade checks installer/finex.wxs: a real
// uninstall removes %LOCALAPPDATA%\finex, and a major upgrade, which
// uninstalls the old version first, never does.
func TestUninstallRemovesDataButNotOnUpgrade(t *testing.T) {
	src, err := os.ReadFile("../../installer/finex.wxs")
	if err != nil {
		t.Fatal(err)
	}
	type setProperty struct {
		ID        string `xml:"Id,attr"`
		Value     string `xml:"Value,attr"`
		Condition string `xml:"Condition,attr"`
	}
	type removeFolderEx struct {
		Property string `xml:"Property,attr"`
		On       string `xml:"On,attr"`
	}
	var wix struct {
		Set    []setProperty    `xml:"Package>SetProperty"`
		Remove []removeFolderEx `xml:"Package>Feature>Component>RemoveFolderEx"`
	}
	if err := xml.Unmarshal(src, &wix); err != nil {
		t.Fatal(err)
	}
	if len(wix.Remove) != 1 || wix.Remove[0].On != "uninstall" || wix.Remove[0].Property == "" {
		t.Fatalf("want one RemoveFolderEx On=uninstall with a Property, got %+v", wix.Remove)
	}
	prop := wix.Remove[0].Property
	var found []setProperty
	for _, s := range wix.Set {
		if s.ID == prop {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one SetProperty for %s, got %d", prop, len(found))
	}
	s := found[0]
	if s.Value != `[LocalAppDataFolder]finex\` {
		t.Errorf("%s = %q, want the app's data folder", prop, s.Value)
	}
	cond := strings.Join(strings.Fields(s.Condition), " ")
	if !strings.Contains(cond, `REMOVE="ALL"`) || !strings.Contains(cond, "NOT UPGRADINGPRODUCTCODE") {
		t.Errorf("condition %q must hold only on a real uninstall: REMOVE=\"ALL\" AND NOT UPGRADINGPRODUCTCODE", s.Condition)
	}
}
