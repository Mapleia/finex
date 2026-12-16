//go:build windows

package main

import (
	"github.com/wailsapp/wails/v2/pkg/options"
	"golang.org/x/sys/windows/registry"
)

// windowsDark reports whether Windows shows apps in dark mode. Anything that
// can't be read counts as light, Windows' default.
func windowsDark() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	light, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && light == 0
}

// windowGround is the window's colour until the page draws: --ground in
// styles.css.
func windowGround(dark bool) *options.RGBA {
	if dark {
		return options.NewRGB(0x14, 0x16, 0x15)
	}
	return options.NewRGB(0xe9, 0xeb, 0xe8)
}
