//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// localDataDir is %LOCALAPPDATA%\finex, the data folder when the installer
// recorded none.
func localDataDir() string {
	d, err := os.UserCacheDir() // %LOCALAPPDATA% on Windows
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "finex")
}

// registryDataDir reads HKCU\Software\finex\DataDir. A missing key or value
// is found=false; any other failure is an error.
func registryDataDir() (dir string, found bool, err error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Software\\finex", registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		dir, _, err = k.GetStringValue("DataDir")
	}
	if err == registry.ErrNotExist {
		return "", false, nil
	}
	return dir, err == nil, err
}

// writeProbe fails when dir can't take a new file. Tests replace it.
var writeProbe = func(dir string) error {
	f, err := os.CreateTemp(dir, ".finex-write-check-*")
	if err != nil {
		return err
	}
	f.Close()
	return os.Remove(f.Name())
}

// chooseDataDir picks the folder holding finex.db, backups, logs and webview:
// the installer's DataDir when lookup finds one, else localDataDir(). Only a
// missing key or value falls back. A recorded folder must be non-empty,
// absolute, an existing directory and writable; otherwise it is an error and
// never replaced by the fallback.
func chooseDataDir(lookup func() (string, bool, error)) (string, error) {
	dir, found, err := lookup()
	if err != nil {
		return "", fmt.Errorf("cannot read the data folder setting: %w", err)
	}
	if !found {
		return localDataDir(), nil
	}
	if dir == "" {
		return "", errors.New("the data folder setting is empty")
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("the data folder %s is not an absolute path", dir)
	}
	dir = filepath.Clean(dir)
	fi, err := os.Stat(dir)
	if err != nil {
		return "", fmt.Errorf("the data folder %s can't be opened: %w", dir, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("the data folder %s is not a folder", dir)
	}
	if err := writeProbe(dir); err != nil {
		return "", fmt.Errorf("the data folder %s is not writable: %w", dir, err)
	}
	return dir, nil
}

// fatalBox shows msg in a native error box; main exits after it.
func fatalBox(msg string) {
	text, _ := windows.UTF16PtrFromString(msg)
	title, _ := windows.UTF16PtrFromString("finex")
	windows.MessageBox(0, text, title, windows.MB_OK|windows.MB_ICONERROR)
}

// exeDir is the install folder; a bundled pdftotext sits in its bin folder.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		wd, _ := os.Getwd()
		return wd
	}
	return filepath.Dir(exe)
}

func windowsVersion() string {
	v := windows.RtlGetVersion()
	return fmt.Sprintf("Windows %d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
}
