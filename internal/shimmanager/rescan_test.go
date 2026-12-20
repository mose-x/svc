package shimmanager

import (
	"os"

	"path/filepath"
	"runtime"
	"slices"
	"svc/internal/config"
	"testing"
)

func execFileName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

func writeExec(t *testing.T, dir, base string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, execFileName(base)), []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
}

func TestDiffShims(t *testing.T) {
	bin := []scannedCmd{{"go", ""}, {"gofmt", ""}, {"ruff", ""}}
	hasAll := func(string) bool { return true }
	for _, tc := range []struct {
		name       string
		mapped     []string
		hasFile    func(string) bool
		wantAdd    []string
		wantRemove []string
	}{
		{"clean state", []string{"go", "gofmt", "ruff"}, hasAll, nil, nil},
		{"post-install tool missing everywhere", []string{"go", "gofmt"}, hasAll, []string{"ruff"}, nil},
		{"mapped but shim file gone", []string{"go", "gofmt", "ruff"}, func(c string) bool { return c != "ruff" }, []string{"ruff"}, nil},
		{"stale mapping after uninstall", []string{"go", "gofmt", "ruff", "pytest"}, hasAll, nil, []string{"pytest"}},
		{"both directions at once", []string{"go", "pytest"}, hasAll, []string{"gofmt", "ruff"}, []string{"pytest"}},
		{"empty mapping takes everything", nil, hasAll, []string{"go", "gofmt", "ruff"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := diffShims(bin, tc.mapped, tc.hasFile)
			if !slices.Equal(d.add, tc.wantAdd) || !slices.Equal(d.remove, tc.wantRemove) {
				t.Errorf("diff = +%v -%v, want +%v -%v", d.add, d.remove, tc.wantAdd, tc.wantRemove)
			}
		})
	}
}

// TestRescanSdkReconcilesAllThreeDirections drives the locked reconcile on a
// temp home: a post-install tool gains a hardlink shim and a mapping entry, a
// deleted binary loses both, and a mapping entry whose shim file was removed
// gets the file back.
func newRescanManager(t *testing.T) *Manager {
	t.Helper()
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
	return New(cfg)
}

func TestRescanSdkReconcilesAllThreeDirections(t *testing.T) {
	m := newRescanManager(t)
	if err := m.ensureShimBinary(); err != nil {
		t.Fatal(err)
	}
	versionDir := t.TempDir()
	binDir := filepath.Join(versionDir, "bin")
	writeExec(t, binDir, "go")
	writeExec(t, binDir, "gofmt")
	if err := m.ConfigureSdk("golang", versionDir, []string{"bin"}, nil); err != nil {
		t.Fatal(err)
	}

	// pip-style post-install addition.
	writeExec(t, binDir, "ruff")
	added, removed, err := m.RescanSdk("golang", versionDir, []string{"bin"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"ruff"}) || len(removed) != 0 {
		t.Fatalf("rescan = +%v -%v, want +[ruff]", added, removed)
	}
	if !m.shimFileExists("ruff") {
		t.Error("ruff shim file missing after rescan")
	}
	cfg := m.GetShimConfig()
	if cfg.Commands["ruff"] != "golang" {
		t.Errorf("ruff mapping = %q, want golang", cfg.Commands["ruff"])
	}

	// Idempotent: a second rescan changes nothing.
	added, removed, err = m.RescanSdk("golang", versionDir, []string{"bin"})
	if err != nil || len(added) != 0 || len(removed) != 0 {
		t.Fatalf("second rescan = +%v -%v (%v), want no change", added, removed, err)
	}

	// Mapping entry whose shim file was deleted gets the file back.
	m.removeShim("gofmt")
	added, _, err = m.RescanSdk("golang", versionDir, []string{"bin"})
	if err != nil || !slices.Equal(added, []string{"gofmt"}) {
		t.Fatalf("missing-file rescan = +%v (%v), want +[gofmt]", added, err)
	}

	// Uninstalled binary loses shim and mapping.
	if err := os.Remove(filepath.Join(binDir, execFileName("ruff"))); err != nil {
		t.Fatal(err)
	}
	added, removed, err = m.RescanSdk("golang", versionDir, []string{"bin"})
	if err != nil || len(added) != 0 || !slices.Equal(removed, []string{"ruff"}) {
		t.Fatalf("stale rescan = +%v -%v (%v), want -[ruff]", added, removed, err)
	}
	if m.shimFileExists("ruff") {
		t.Error("ruff shim file survived the stale cleanup")
	}
	if _, ok := m.GetShimConfig().Commands["ruff"]; ok {
		t.Error("ruff mapping survived the stale cleanup")
	}
}

// TestRescanSdkLeavesUnconfiguredSdkAlone: no recorded entry means ConfigureSdk
// owns creation; the rescan must not invent one.
func TestRescanSdkLeavesUnconfiguredSdkAlone(t *testing.T) {
	m := newRescanManager(t)
	versionDir := t.TempDir()
	writeExec(t, filepath.Join(versionDir, "bin"), "go")
	added, removed, err := m.RescanSdk("golang", versionDir, []string{"bin"})
	if err != nil || len(added) != 0 || len(removed) != 0 {
		t.Fatalf("rescan of unconfigured SDK = +%v -%v (%v), want nothing", added, removed, err)
	}
	if _, ok := m.GetShimConfig().SdkTypes["golang"]; ok {
		t.Error("rescan invented a SdkTypes entry")
	}
}
