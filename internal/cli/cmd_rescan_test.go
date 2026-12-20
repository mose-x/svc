package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// extraToolName is a bin executable the install-time snapshot never saw.
func extraToolName() string {
	if runtime.GOOS == "windows" {
		return "extra-tool.exe"
	}
	return "extra-tool"
}

// TestSwitchSameVersionRescansShims pins the report's P2 remedy: switching to
// the already-active version is no longer a pure no-op -- it reconciles the
// shims, so pip/npm post-install tools become reachable.
func TestSwitchSameVersionRescansShims(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	var home string
	run := sharedHome(t, func(h string) {
		home = h
		seedGoVersion(h, "1.22.0", "1.23.0")
		setActiveVersion(t, h, goSdk, "1.23.0")
		shimsOnPath(t, h)
	})
	// A real switch produces the install-time shim snapshot; the same-version
	// switch under test must then reconcile what pip/npm added afterwards.
	code, _ := run("switch", goSdk, "1.22.0", "--yes")
	if code != ExitOK {
		t.Fatalf("seed switch exited %d", code)
	}
	binDir := filepath.Join(home, ".svc", goSdk, "1.22.0", "go", "bin")
	if err := os.WriteFile(filepath.Join(binDir, extraToolName()), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	code, s := run("switch", goSdk, "1.22.0", "--yes")
	if code != ExitOK {
		t.Fatalf("same-version switch exited %d: %s", code, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(home, ".svc", "shims", extraToolName())); err != nil {
		t.Errorf("same-version switch did not rescan: %v", err)
	}
	if !strings.Contains(s.stdout.String()+s.stderr.String(), "1.22.0") {
		t.Errorf("the already-active warning disappeared:\n%s\n%s", s.stdout, s.stderr)
	}
}

// TestDoctorRepairsPostInstallAndStaleShims pins the report's P3 remedy: the
// shims-config check reconciles all three directions and says it repaired.
func TestDoctorRepairsPostInstallAndStaleShims(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	var home string
	run := sharedHome(t, func(h string) {
		home = h
		seedGoVersion(h, "1.22.0", "1.23.0")
		setActiveVersion(t, h, goSdk, "1.23.0")
		shimsOnPath(t, h)
	})
	if code, _ := run("switch", goSdk, "1.22.0", "--yes"); code != ExitOK {
		t.Fatalf("seed switch exited %d", code)
	}
	binDir := filepath.Join(home, ".svc", goSdk, "1.22.0", "go", "bin")
	// bin has it, mapping does not (pip-style addition).
	if err := os.WriteFile(filepath.Join(binDir, extraToolName()), []byte("#!/bin/sh\n"), 0755); err != nil {
		t.Fatal(err)
	}
	// mapping has it, bin does not (stale entry): register a phantom command.
	shimsPath := filepath.Join(home, ".svc", "shims.json")
	raw, err := os.ReadFile(shimsPath)
	if err != nil {
		t.Fatal(err)
	}
	phantom := "phantom-tool"
	if runtime.GOOS == "windows" {
		phantom += ".exe"
	}
	patched := strings.Replace(string(raw), `"commands": {`, `"commands": {"`+phantom+`": "`+goSdk+`",`, 1)
	if patched == string(raw) {
		t.Fatalf("could not inject phantom mapping into %s", raw)
	}
	if err := os.WriteFile(shimsPath, []byte(patched), 0644); err != nil {
		t.Fatal(err)
	}

	code, s := run("--json", "doctor")
	result := doctorResult(t, s)
	if code != ExitOK {
		t.Fatalf("doctor exited %d (repaired is not broken): %s; checks=%+v", code, s.stderr, result.Checks)
	}
	check := checkNamed(t, result, checkShimsConfig)
	if check.Status != doctorRepaired {
		t.Fatalf("shims-config = %+v, want repaired", check)
	}
	if !strings.Contains(check.Detail, "+1") || !strings.Contains(check.Detail, "-1") {
		t.Errorf("detail %q does not report +1 -1", check.Detail)
	}
	if _, err := os.Stat(filepath.Join(home, ".svc", "shims", extraToolName())); err != nil {
		t.Errorf("doctor did not add the post-install shim: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".svc", "shims", phantom)); err == nil {
		t.Error("doctor kept the stale phantom shim")
	}
}
