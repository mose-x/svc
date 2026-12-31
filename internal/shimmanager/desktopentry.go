package shimmanager

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"svc/internal/logger"
)

// desktopIconPNG is the rounded white-background tile every platform ships as
// "the" SVC logo: the macOS bundle icon, the Linux .desktop/hicolor icons and
// (since the icon round) the Windows exe/installer icons and the Linux window
// icon all come from this one artwork.
//
//go:embed desktop-icon.png
var desktopIconPNG []byte

// desktopEntryName is the file name the packaged .desktop uses, so a
// user-level entry with the same name overrides it instead of adding a second
// launcher next to it.
const desktopEntryName = "sdkversioncontrol.desktop"

// linuxDesktopEntry renders the user-level desktop entry for the running
// binary. Quoting the Exec path keeps binaries under directories with spaces
// launchable; StartupWMClass must stay SVC, the WM_CLASS wails sets, or the
// dock cannot match the running window to this entry and falls back to a
// generic icon -- the exact failure the four-platform icon round fixed.
func linuxDesktopEntry(exe string) string {
	return fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=SVC
Comment=Manage SDK versions in one place
Exec="%s" --gui
Icon=sdkversioncontrol
Terminal=false
Categories=Development;
StartupWMClass=SVC
`, exe)
}

// ensureLinuxDesktopEntry writes the user-level .desktop entry and the hicolor
// icons next to it, so the dock and the app grid show the SVC tile no matter
// how the binary was installed: a package, a bare download, or a self-updated
// binary whose package entry went stale. It is idempotent and cheap: the entry
// is rewritten only when its Exec line no longer names the running binary.
func ensureLinuxDesktopEntry(goos, home, exe string) {
	if goos != "linux" || home == "" || exe == "" {
		return
	}
	apps := filepath.Join(home, ".local", "share", "applications")
	entry := filepath.Join(apps, desktopEntryName)
	want := linuxDesktopEntry(exe)
	if got, err := os.ReadFile(entry); err != nil || string(got) != want {
		if err := os.MkdirAll(apps, 0755); err != nil {
			logger.Warn("Cannot create %s: %v", apps, err)
			return
		}
		if err := os.WriteFile(entry, []byte(want), 0644); err != nil {
			logger.Warn("Cannot write the desktop entry %s: %v", entry, err)
			return
		}
		logger.Info("SVC desktop entry ready: %s", entry)
	}
	// One tile per size the dock and the grid actually ask for. GTK scales a
	// larger PNG down fine; a missing size is what makes a dock fall back to
	// the generic icon.
	for _, sz := range []int{48, 128, 256} {
		dir := filepath.Join(home, ".local", "share", "icons", "hicolor", fmt.Sprintf("%dx%d", sz, sz), "apps")
		dst := filepath.Join(dir, "sdkversioncontrol.png")
		if _, err := os.Stat(dst); err == nil {
			continue
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			logger.Warn("Cannot create %s: %v", dir, err)
			continue
		}
		if err := os.WriteFile(dst, desktopIconPNG, 0644); err != nil {
			logger.Warn("Cannot write the hicolor icon %s: %v", dst, err)
		}
	}
}

// entryExecLine extracts the Exec line of a desktop entry, for tests and for
// deciding whether a stale entry needs rewriting.
func entryExecLine(content string) string {
	for _, line := range strings.Split(content, "\n") {
		if strings.HasPrefix(line, "Exec=") {
			return line
		}
	}
	return ""
}
