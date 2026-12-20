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
		// Idempotent: a second call keeps the link, and once the link is a
		// hardlink to the current base shim it is left completely alone.
		m.ensureSvcShimLink()
		link := filepath.Join(dir, "svc.exe")
		li, err := os.Stat(link)
		if err != nil {
			t.Fatalf("svc.exe gone after second call: %v", err)
		}
		bi, err := os.Stat(filepath.Join(dir, "svc-shim.exe"))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(li, bi) {
			t.Error("svc.exe is not a hardlink of svc-shim.exe")
		}
		return
	}
	for _, name := range []string{"svc", "svc.exe"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("shims/%s created on %s; Unix must not shadow the direct app binary", name, runtime.GOOS)
		}
	}
}
