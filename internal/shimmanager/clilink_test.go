package shimmanager

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestEnsureCliLink pins the macOS CLI entry point: ~/.local/bin/svc is a
// symlink to the running (resolved) binary, refreshed when it points
// elsewhere, and never created on other platforms.
func TestEnsureCliLink(t *testing.T) {
	m := newTestManager(t)
	link := filepath.Join(m.cfg.HomeDir(), ".local", "bin", "svc")

	if runtime.GOOS != "darwin" {
		m.ensureCliLink()
		if _, err := os.Lstat(link); err == nil {
			t.Errorf("CLI link created on %s; only macOS uses it", runtime.GOOS)
		}
		return
	}

	m.ensureCliLink()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	target, err := os.Readlink(link)
	if err != nil {
		t.Fatalf("~/.local/bin/svc not created: %v", err)
	}
	if target != want {
		t.Errorf("link target = %q, want the running binary %q", target, want)
	}

	// Idempotent: a second call keeps the link.
	m.ensureCliLink()
	if target, err := os.Readlink(link); err != nil || target != want {
		t.Errorf("second call changed the link: (%q, %v)", target, err)
	}

	// A stale link (app moved / self-update) is repointed, not left dangling.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/nonexistent/old-svc", link); err != nil {
		t.Fatal(err)
	}
	m.ensureCliLink()
	if target, err := os.Readlink(link); err != nil || target != want {
		t.Errorf("stale link not healed: (%q, %v)", target, err)
	}
}
