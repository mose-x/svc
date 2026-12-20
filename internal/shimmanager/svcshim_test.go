package shimmanager

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestEnsureSvcShimLink pins the Windows CLI entry point: shims/svc.exe must
// exist as a hardlink to the console-subsystem base shim (identical bytes),
// so `svc` in cmd.exe gets a process cmd waits for, with working stdio and a
// real exit code. On Unix the link must NOT be created -- the terminal execs
// the app binary directly there.
func TestEnsureSvcShimLink(t *testing.T) {
	m := newTestManager(t)
	if err := m.ensureShimBinary(); err != nil {
		t.Fatalf("ensureShimBinary: %v", err)
	}
	m.ensureSvcShimLink()

	dir := m.cfg.ShimsDir()
	if runtime.GOOS == "windows" {
		svc, err := os.ReadFile(filepath.Join(dir, "svc.exe"))
		if err != nil {
			t.Fatalf("shims/svc.exe missing: %v", err)
		}
		base, err := os.ReadFile(filepath.Join(dir, "svc-shim.exe"))
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(svc, base) {
			t.Error("svc.exe bytes differ from svc-shim.exe; the hardlink/copy target is wrong")
		}
		// Idempotent: a second call rebuilds the link without error.
		m.ensureSvcShimLink()
		if _, err := os.Stat(filepath.Join(dir, "svc.exe")); err != nil {
			t.Errorf("svc.exe gone after second call: %v", err)
		}
		return
	}
	for _, name := range []string{"svc", "svc.exe"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("shims/%s created on %s; Unix must not shadow the direct app binary", name, runtime.GOOS)
		}
	}
}
