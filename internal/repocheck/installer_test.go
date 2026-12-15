package repocheck

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

// TestInstallerDataFolder checks installer/finex.wxs: the install is per
// user, both folders are written to HKCU\\Software\\finex and read back from it,
// a major upgrade skips the folder dialogs, and a real uninstall deletes the
// data folder recorded in the registry while an upgrade, which uninstalls the
// old version first, never does.
// regKey is the registry key the installer writes and the app reads.
const regKey = "Software\\finex"

func TestInstallerDataFolder(t *testing.T) {
	src, err := os.ReadFile("../../installer/finex.wxs")
	if err != nil {
		t.Fatal(err)
	}
	type registrySearch struct {
		Root string `xml:"Root,attr"`
		Key  string `xml:"Key,attr"`
		Name string `xml:"Name,attr"`
	}
	type property struct {
		ID     string           `xml:"Id,attr"`
		Search []registrySearch `xml:"RegistrySearch"`
	}
	type setProperty struct {
		ID        string `xml:"Id,attr"`
		Value     string `xml:"Value,attr"`
		Condition string `xml:"Condition,attr"`
	}
	type publish struct {
		Dialog    string `xml:"Dialog,attr"`
		Control   string `xml:"Control,attr"`
		Value     string `xml:"Value,attr"`
		Condition string `xml:"Condition,attr"`
	}
	type registryValue struct {
		Name string `xml:"Name,attr"`
		Type string `xml:"Type,attr"`
		// Value is the text written, e.g. "[DATAFOLDER]".
		Value string `xml:"Value,attr"`
	}
	type registryKey struct {
		Root   string          `xml:"Root,attr"`
		Key    string          `xml:"Key,attr"`
		Values []registryValue `xml:"RegistryValue"`
	}
	type removeFolderEx struct {
		Property string `xml:"Property,attr"`
		On       string `xml:"On,attr"`
	}
	var wix struct {
		Package struct {
			Scope   string           `xml:"Scope,attr"`
			Props   []property       `xml:"Property"`
			Set     []setProperty    `xml:"SetProperty"`
			Publish []publish        `xml:"UI>Publish"`
			Keys    []registryKey    `xml:"Feature>Component>RegistryKey"`
			Remove  []removeFolderEx `xml:"Feature>Component>RemoveFolderEx"`
		} `xml:"Package"`
	}
	if err := xml.Unmarshal(src, &wix); err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }

	if wix.Package.Scope != "perUser" {
		t.Errorf("want Package Scope=perUser, got %q", wix.Package.Scope)
	}

	// Both values are written under HKCU\\Software\\finex with the folder properties.
	written := map[string]string{}
	for _, k := range wix.Package.Keys {
		if k.Root == "HKCU" && k.Key == regKey {
			for _, v := range k.Values {
				written[v.Name] = v.Value
			}
		}
	}
	if written["InstallDir"] != "[INSTALLFOLDER]" || written["DataDir"] != "[DATAFOLDER]" {
		t.Errorf("HKCU\\Software\\finex values = %v, want InstallDir=[INSTALLFOLDER] and DataDir=[DATAFOLDER]", written)
	}

	// Each folder property is preloaded from the value written for it.
	search := map[string]registrySearch{}
	for _, p := range wix.Package.Props {
		for _, s := range p.Search {
			search[p.ID] = s
		}
	}
	for prop, name := range map[string]string{"INSTALLFOLDER": "InstallDir", "DATAFOLDER": "DataDir"} {
		s := search[prop]
		if s.Root != "HKCU" || s.Key != regKey || s.Name != name {
			t.Errorf("%s RegistrySearch = %+v, want HKCU Software\\finex %s", prop, s, name)
		}
	}

	// A major upgrade skips both folder dialogs; a first install shows them.
	hasPublish := func(dialog, control, value, wantInCond string) bool {
		for _, p := range wix.Package.Publish {
			if p.Dialog == dialog && p.Control == control && p.Value == value && strings.Contains(norm(p.Condition), wantInCond) {
				return true
			}
		}
		return false
	}
	if !hasPublish("LicenseAgreementDlg", "Next", "InstallDirDlg", "NOT WIX_UPGRADE_DETECTED") {
		t.Error("the licence dialog must go to the install folder dialog only when no upgrade is detected")
	}
	if !hasPublish("LicenseAgreementDlg", "Next", "VerifyReadyDlg", "AND WIX_UPGRADE_DETECTED") {
		t.Error("on a detected upgrade the licence dialog must skip to the verify dialog")
	}
	if !hasPublish("InstallDirDlg", "Next", "DataDirDlg", "") ||
		!hasPublish("VerifyReadyDlg", "Back", "DataDirDlg", "NOT WIX_UPGRADE_DETECTED") {
		t.Error("the data folder dialog must sit between the install folder dialog and the verify dialog")
	}

	// The uninstall deletes the folder named by the registry value, never on upgrade.
	if len(wix.Package.Remove) != 1 || wix.Package.Remove[0].On != "uninstall" || wix.Package.Remove[0].Property == "" {
		t.Fatalf("want one RemoveFolderEx On=uninstall with a Property, got %+v", wix.Package.Remove)
	}
	prop := wix.Package.Remove[0].Property
	var found []setProperty
	for _, s := range wix.Package.Set {
		if s.ID == prop {
			found = append(found, s)
		}
	}
	if len(found) != 1 {
		t.Fatalf("want one SetProperty for %s, got %d", prop, len(found))
	}
	s := found[0]
	src2 := strings.Trim(s.Value, "[]")
	if s.Value != "["+src2+"]" || search[src2].Name != "DataDir" || search[src2].Root != "HKCU" || search[src2].Key != regKey {
		t.Errorf("%s = %q, want the DataDir registry value through a RegistrySearch property", prop, s.Value)
	}
	cond := norm(s.Condition)
	if !strings.Contains(cond, `REMOVE="ALL"`) || !strings.Contains(cond, "NOT UPGRADINGPRODUCTCODE") {
		t.Errorf("condition %q must hold only on a real uninstall: REMOVE=\"ALL\" AND NOT UPGRADINGPRODUCTCODE", s.Condition)
	}
}
