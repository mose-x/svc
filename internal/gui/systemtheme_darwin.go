//go:build darwin

package gui

import (
	"os/exec"
	"strings"
)

// systemIsDark reads the macOS appearance: `defaults read -g
// AppleInterfaceStyle` prints "Dark" in dark mode and fails in light mode.
func systemIsDark() bool {
	out, err := exec.Command("defaults", "read", "-g", "AppleInterfaceStyle").Output()
	return err == nil && strings.TrimSpace(string(out)) == "Dark"
}
