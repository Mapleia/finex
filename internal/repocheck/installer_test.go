package repocheck

import (
	"encoding/xml"
	"os"
	"strings"
	"testing"
)

// regKey is the registry key the installer writes and the app reads.
const regKey = "Software\\finex"

// TestInstallerDataFolder checks installer/finex.wxs: the install is per
// user, both folders are written to HKCU\\Software\\finex and read back from it,
// a major upgrade skips the folder dialogs, and a real uninstall deletes only
// what finex makes in the data folder recorded in the registry, while an
// upgrade, which uninstalls the old version first, deletes nothing.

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
	// remove is a RemoveFile, RemoveFolder or util:RemoveFolderEx row.
	type remove struct {
		Name      string `xml:"Name,attr"`
		Property  string `xml:"Property,attr"`
		Directory string `xml:"Directory,attr"`
		On        string `xml:"On,attr"`
	}
	var wix struct {
		Package struct {
			Scope   string        `xml:"Scope,attr"`
			Props   []property    `xml:"Property"`
			Set     []setProperty `xml:"SetProperty"`
			Publish []publish     `xml:"UI>Publish"`
			Keys    []registryKey `xml:"Feature>Component>RegistryKey"`
			Files   []remove      `xml:"Feature>Component>RemoveFile"`
			Folders []remove      `xml:"Feature>Component>RemoveFolder"`
			Trees   []remove      `xml:"Feature>Component>RemoveFolderEx"`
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

	// Deletion properties: those set from the DataDir registry value, mapped to
	// the subfolder they name ("" for the data folder itself). Each is set only
	// on a real uninstall of a folder value, so an unset one deletes nothing.
	sub := map[string]string{}
	for _, s := range wix.Package.Set {
		from, rest, ok := strings.Cut(strings.TrimPrefix(s.Value, "["), "]")
		if !strings.HasPrefix(s.Value, "[") || !ok || search[from].Name != "DataDir" || search[from].Root != "HKCU" || search[from].Key != regKey {
			continue
		}
		cond := norm(s.Condition)
		if !strings.Contains(cond, `REMOVE~="ALL" AND NOT UPGRADINGPRODUCTCODE`) || !strings.Contains(cond, from+` >> "\"`) {
			t.Errorf("%s condition %q must hold only on a real uninstall of a folder value: %s >> \"\\\" AND REMOVE~=\"ALL\" AND NOT UPGRADINGPRODUCTCODE", s.ID, s.Condition, from)
		}
		sub[s.ID] = rest
	}

	// Recursive deletes cover exactly finex's own subfolders, never the data folder.
	trees := map[string]bool{}
	for _, r := range wix.Package.Trees {
		rest, ok := sub[r.Property]
		if !ok || rest == "" || r.On != "uninstall" {
			t.Errorf("RemoveFolderEx %+v must be On=uninstall on a finex subfolder of the data folder", r)
		}
		trees[rest] = true
	}
	for _, want := range []string{`backups\`, `logs\`, `webview\`} {
		if !trees[want] {
			t.Errorf("no RemoveFolderEx deletes the data folder's %s", want)
		}
	}

	// File deletes in the data folder cover exactly the files finex makes there.
	files := map[string]bool{}
	for _, r := range wix.Package.Files {
		if rest, ok := sub[r.Property]; !ok || rest != "" || r.Directory != "" || r.On != "uninstall" {
			t.Errorf("RemoveFile %+v must be On=uninstall in the data folder's deletion property", r)
		}
		files[r.Name] = true
	}
	for _, want := range []string{"finex.db", "finex.db-wal", "finex.db-shm", "finex.db-journal", ".finex-write-check-*"} {
		if !files[want] {
			t.Errorf("no RemoveFile deletes %s from the data folder", want)
		}
	}
	if len(files) != 5 {
		t.Errorf("RemoveFile names = %v, want only the files finex makes", files)
	}

	// The data folder itself goes only when empty: a RemoveFolder, never a tree.
	var dataFolder bool
	for _, r := range wix.Package.Folders {
		if r.Directory == "DATAFOLDER" && r.On == "uninstall" {
			dataFolder = true
		}
		if _, ok := sub[r.Property]; r.Property != "" && !ok {
			t.Errorf("RemoveFolder %+v uses a property not set under the uninstall condition", r)
		}
	}
	if !dataFolder {
		t.Error("want a RemoveFolder On=uninstall for DATAFOLDER, which removes it only when empty")
	}
}
