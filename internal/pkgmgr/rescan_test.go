package pkgmgr

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"svc/internal/config"
	"svc/internal/sdk"
	"svc/internal/shimmanager"
)

func TestManagerParentSdk(t *testing.T) {
	for name, want := range map[string]string{
		"npm": "nodejs", "yarn": "nodejs", "pnpm": "nodejs", "cnpm": "nodejs",
		"nrm": "nodejs", "corepack": "nodejs", "composer": "php", "pip": "python",
		"nosuch": "",
	} {
		if got := managerParentSdk(name); got != want {
			t.Errorf("managerParentSdk(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestRescanShimsAfterPackageManagerMutation pins the node-side hole the gap
// report left open: svc's own pkg install must leave the new command on PATH.
func TestRescanShimsAfterPackageManagerMutation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(filepath.Join(home, ".svc"))
	if err := os.MkdirAll(cfg.ShimsDir(), 0755); err != nil {
		t.Fatal(err)
	}
	shimMgr := shimmanager.New(cfg)
	if err := shimMgr.EnsureSetup(); err != nil {
		// EnsureSetup touches the registry on Windows; the rescan itself does
		// not, so install the base shim by hand there instead.
		if runtime.GOOS != "windows" {
			t.Fatal(err)
		}
	}
	if !shimMgr.ShimBinaryInstalled() {
		if err := os.WriteFile(filepath.Join(cfg.ShimsDir(), "svc-shim.exe"), []byte("fake"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	registry := sdk.NewRegistry(cfg, nil)
	s := New(cfg, registry, shimMgr)

	versionDir := cfg.SdkVersionDir("nodejs", "22.0.0")
	binDir := filepath.Join(versionDir, "bin")
	if runtime.GOOS == "windows" {
		binDir = versionDir
	}
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatal(err)
	}
	nodeName, yarnName := "node", "yarn"
	if runtime.GOOS == "windows" {
		nodeName, yarnName = "node.exe", "yarn.exe"
	}
	if err := os.WriteFile(filepath.Join(binDir, nodeName), []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetActiveVersion("nodejs", "22.0.0"); err != nil {
		t.Fatal(err)
	}
	if err := shimMgr.ConfigureSdk("nodejs", versionDir, registry.Get("nodejs").GetBinDirs(), nil); err != nil {
		t.Fatal(err)
	}
	// npm install -g yarn lands after the snapshot.
	if err := os.WriteFile(filepath.Join(binDir, yarnName), []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	s.rescanShims(managerParentSdk("yarn"))
	if _, err := os.Stat(filepath.Join(cfg.ShimsDir(), yarnName)); err != nil {
		t.Errorf("yarn shim missing after pkg-mutation rescan: %v", err)
	}
	if got := shimMgr.GetShimConfig().Commands["yarn"]; got != "nodejs" {
		t.Errorf("yarn mapping = %q, want nodejs", got)
	}
	// nil shimMgr (pure-helper tests) must stay a no-op, not a panic.
	New(cfg, registry, nil).rescanShims("nodejs")
}
