//go:build !windows

package cli

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCountInactiveVersionsUnreadableDir is the other half of the absent-dir
// rule: a directory that exists but cannot be read is a real failure, because
// the count goes into a question the user answers and a wrong zero would hide a
// broken directory behind an approved no-op. Root defeats the permission bit,
// so the test skips itself there.
func TestCountInactiveVersionsUnreadableDir(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root; a 0000 directory is still readable")
	}
	dir := t.TempDir()
	locked := filepath.Join(dir, "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	if _, err := countInactiveVersions(locked, ""); err == nil {
		t.Error("an unreadable SDK directory must surface an error, got nil")
	}
}
