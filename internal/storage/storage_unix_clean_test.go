//go:build !windows

package storage

import (
	"os"
	"path/filepath"
	"testing"

	"svc/internal/config"
)

// TestCleanTmpCache_UnreadableDirStillErrors is the other half of the absent-dir
// rule: "absent" means nothing to clean, but a directory that exists and cannot
// be read is a real failure and must surface. Running as root defeats the
// permission bit, so the test skips itself there (CI's Linux runners are root).
func TestCleanTmpCache_UnreadableDirStillErrors(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root; a 0000 directory is still readable")
	}
	dir := t.TempDir()
	tmp := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tmp, 0o755) })

	cfg := &config.Config{}
	cfg.SetSvcDir(dir)
	app := NewManager(cfg, nil, nil, nil, nil)
	if err := app.CleanTmpCache(); err == nil {
		t.Fatal("an unreadable cache directory must surface an error, got nil")
	}
}
