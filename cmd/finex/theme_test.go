//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The window's first colour is the page's own ground, so opening doesn't flash.
func TestWindowGround(t *testing.T) {
	css, err := os.ReadFile("frontend/styles.css")
	if err != nil {
		t.Fatal(err)
	}
	l, d := windowGround(false), windowGround(true)
	want := fmt.Sprintf("--ground: light-dark(#%02x%02x%02x, #%02x%02x%02x);", l.R, l.G, l.B, d.R, d.G, d.B)
	if !strings.Contains(string(css), want) || l.A != 255 || d.A != 255 {
		t.Errorf("styles.css lacks %q, or a colour isn't opaque", want)
	}
}
