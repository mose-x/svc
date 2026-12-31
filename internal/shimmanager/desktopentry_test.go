package shimmanager

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLinuxDesktopEntryContent(t *testing.T) {
	got := linuxDesktopEntry("/opt/svc with space/svc")
	for _, want := range []string{
		"[Desktop Entry]",
		"Name=SVC",
		`Exec="/opt/svc with space/svc" --gui`,
		"Icon=sdkversioncontrol",
		"StartupWMClass=SVC",
		"Terminal=false",
	} {
		if !contains(got, want) {
			t.Errorf("desktop entry missing %q:\n%s", want, got)
		}
	}
	if line := entryExecLine(got); line != `Exec="/opt/svc with space/svc" --gui` {
		t.Errorf("entryExecLine = %q", line)
	}
}

func contains(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}

// TestEnsureLinuxDesktopEntryWritesEntryAndIcons drives the self-heal against a
// temporary home: the entry names the running binary, the icons land in the
// hicolor sizes the dock asks for, and a second call is a no-op that does not
// rewrite anything.
func TestEnsureLinuxDesktopEntryWritesEntryAndIcons(t *testing.T) {
	home := t.TempDir()
	exe := filepath.Join(home, "bin", "svc")
	if err := os.MkdirAll(filepath.Dir(exe), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("x"), 0755); err != nil {
		t.Fatal(err)
	}

	ensureLinuxDesktopEntry("linux", home, exe)
	entry := filepath.Join(home, ".local", "share", "applications", desktopEntryName)
	raw, err := os.ReadFile(entry)
	if err != nil {
		t.Fatalf("the desktop entry was not written: %v", err)
	}
	if want := linuxDesktopEntry(exe); string(raw) != want {
		t.Errorf("entry =\n%s\nwant\n%s", raw, want)
	}
	for _, sz := range []string{"48x48", "128x128", "256x256"} {
		icon := filepath.Join(home, ".local", "share", "icons", "hicolor", sz, "apps", "sdkversioncontrol.png")
		st, err := os.Stat(icon)
		if err != nil {
			t.Fatalf("hicolor %s icon missing: %v", sz, err)
		}
		if st.Size() != int64(len(desktopIconPNG)) {
			t.Errorf("hicolor %s icon is %d bytes, want the embedded tile's %d", sz, st.Size(), len(desktopIconPNG))
		}
	}

	// Idempotent: a second run rewrites nothing.
	before, _ := os.Stat(entry)
	ensureLinuxDesktopEntry("linux", home, exe)
	after, _ := os.Stat(entry)
	if !before.ModTime().Equal(after.ModTime()) {
		t.Error("a unchanged setup rewrote the desktop entry")
	}

	// A self-update moves the binary: the entry follows.
	moved := filepath.Join(home, "bin2", "svc")
	if err := os.MkdirAll(filepath.Dir(moved), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(moved, []byte("x"), 0755); err != nil {
		t.Fatal(err)
	}
	ensureLinuxDesktopEntry("linux", home, moved)
	raw, _ = os.ReadFile(entry)
	if line := entryExecLine(string(raw)); line != `Exec="`+moved+`" --gui` {
		t.Errorf("after a move the entry still says %q", line)
	}
}

func TestEnsureLinuxDesktopEntryIsANoOpOffLinux(t *testing.T) {
	home := t.TempDir()
	ensureLinuxDesktopEntry("darwin", home, "/x/svc")
	ensureLinuxDesktopEntry("windows", home, `C:\x\svc.exe`)
	if entries, err := os.ReadDir(filepath.Join(home, ".local")); err == nil && len(entries) != 0 {
		t.Errorf("a non-Linux host got desktop files: %v", entries)
	}
}
