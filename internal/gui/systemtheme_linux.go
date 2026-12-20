//go:build linux

package gui

import (
	"os/exec"
	"strings"
)

// systemIsDark asks GNOME's color-scheme (prefer-dark). Desktops without
// gsettings keep the historical dark background.
func systemIsDark() bool {
	out, err := exec.Command("gsettings", "get", "org.gnome.desktop.interface", "color-scheme").Output()
	return err == nil && strings.Contains(string(out), "prefer-dark")
}
