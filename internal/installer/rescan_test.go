package installer

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func rescanExecName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// TestRescanShimsHealsPostInstallTools is the report's P1 acceptance: after
// the install-time snapshot, a tool appearing in the active version's bin
// dir gains a shim through the official service entry point.
func TestRescanShimsHealsPostInstallTools(t *testing.T) {
	s, cfg := newShimTestService(t)
	installBaseShimBinary(t, cfg)
	versionDir := cfg.SdkVersionDir("nodejs", "22.0.0")
	binDir := filepath.Join(versionDir, "bin")
	if runtime.GOOS == "windows" {
		binDir = versionDir
	}
	for _, name := range []string{"node", "npm"} {
		if err := os.MkdirAll(binDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(binDir, rescanExecName(name)), []byte("fake"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := cfg.SetActiveVersion("nodejs", "22.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := s.shimMgr.ConfigureSdk("nodejs", versionDir, s.registry.Get("nodejs").GetBinDirs(), nil); err != nil {
		t.Fatal(err)
	}

	// npm install -g lands a new binary after the snapshot.
	if err := os.WriteFile(filepath.Join(binDir, rescanExecName("yarn")), []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	added, removed, err := s.RescanShims("nodejs")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"yarn"}) || len(removed) != 0 {
		t.Fatalf("RescanShims = +%v -%v, want +[yarn]", added, removed)
	}
	if _, err := os.Stat(filepath.Join(cfg.ShimsDir(), rescanExecName("yarn"))); err != nil {
		t.Errorf("yarn shim missing: %v", err)
	}

	// The write-level startup refresh heals the same gap without doctor.
	if err := os.WriteFile(filepath.Join(binDir, rescanExecName("pnpm")), []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	s.RefreshStaleShims()
	if _, err := os.Stat(filepath.Join(cfg.ShimsDir(), rescanExecName("pnpm"))); err != nil {
		t.Errorf("startup refresh did not heal pnpm: %v", err)
	}
}

// TestRescanShimsUnknownSdkIsCoded keeps the error contract.
func TestRescanShimsUnknownSdkIsCoded(t *testing.T) {
	s, _ := newShimTestService(t)
	if _, _, err := s.RescanShims("nosuchsdk"); err == nil {
		t.Fatal("unknown SDK accepted")
	}
}
