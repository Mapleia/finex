//go:build windows

package main

import (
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
	if err == registry.ErrNotExist {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	dir, _, err = k.GetStringValue("DataDir")
	if err == registry.ErrNotExist {
		return "", false, nil
	}
	return dir, err == nil, err
}

// chooseDataDir picks the folder holding finex.db, backups, logs and webview:
// the installer's DataDir when lookup finds a non-empty one, else fallback().
// A recorded folder must be absolute, an existing directory and writable;
// otherwise it is an error and never replaced by the fallback.
func chooseDataDir(lookup func() (string, bool, error), fallback func() string) (string, error) {
	dir, found, err := lookup()
	if err != nil {
		return "", fmt.Errorf("cannot read the data folder setting: %w", err)
	}
	if !found || dir == "" {
		return fallback(), nil
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("the data folder %s is not an absolute path", dir)
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return "", fmt.Errorf("the data folder %s does not exist", dir)
	}
	f, err := os.CreateTemp(dir, ".finex-write-check-*")
	if err != nil {
		return "", fmt.Errorf("the data folder %s is not writable: %w", dir, err)
	}
	f.Close()
	os.Remove(f.Name())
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
