//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestImportSwitchUninstallLifecycle walks the whole life of an SDK through the
// real binary: two imports, a switch back, an uninstall of the inactive version
// and then of the active one. Every step is checked twice -- once through what
// svc reports, once through what the filesystem and the shim actually do --
// because the failures this project has shipped were disagreements between
// those two, not wrong answers from either alone.
func TestImportSwitchUninstallLifecycle(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")

	first := fakeNodeSDK(t, "20.11.1")
	h.mustRun(t, "import", "nodejs", first, "--yes")
	firstVer := trimmed(h.mustRun(t, "current", "nodejs").stdout)
	if !strings.Contains(firstVer, "20.11.1") {
		t.Fatalf("after importing 20.11.1, `svc current nodejs` printed %q", firstVer)
	}
	if got := trimmed(h.runShim(t, "node", "--version").stdout); got != "v20.11.1" {
		t.Fatalf("the node shim printed %q, want v20.11.1", got)
	}

	second := fakeNodeSDK(t, "22.1.0")
	h.mustRun(t, "import", "nodejs", second, "--yes")
	secondVer := trimmed(h.mustRun(t, "current", "nodejs").stdout)
	if !strings.Contains(secondVer, "22.1.0") {
		t.Fatalf("importing a second version must activate it; `svc current nodejs` printed %q", secondVer)
	}
	if got := trimmed(h.runShim(t, "node", "--version").stdout); got != "v22.1.0" {
		t.Fatalf("after the second import the shim printed %q, want v22.1.0", got)
	}

	// Switching back is the operation users run most and the one a pure
	// "already installed" short circuit used to skip.
	h.mustRun(t, "switch", "nodejs", firstVer, "--yes")
	if got := trimmed(h.runShim(t, "node", "--version").stdout); got != "v20.11.1" {
		t.Fatalf("after switching back the shim printed %q, want v20.11.1", got)
	}
	if got := trimmed(h.mustRun(t, "current", "nodejs").stdout); got != firstVer {
		t.Fatalf("`svc current nodejs` = %q after the switch, want %q", got, firstVer)
	}

	// The JSON envelope is a machine contract: installDir must point inside
	// this throwaway home, and conflicts must be an array rather than null.
	status := h.mustRun(t, "status", "nodejs", "--json")
	var envelope struct {
		Status     map[string]any `json:"status"`
		Conflicts  []string       `json:"conflicts"`
		InstallDir string         `json:"installDir"`
	}
	if err := json.Unmarshal([]byte(status.stdout), &envelope); err != nil {
		t.Fatalf("`svc status nodejs --json` is not JSON: %v\n%s", err, status.stdout)
	}
	if envelope.Status == nil {
		t.Errorf("the status envelope has no status object:\n%s", status.stdout)
	}
	if envelope.Conflicts == nil {
		t.Errorf("conflicts must be an array, never null:\n%s", status.stdout)
	}
	if !strings.HasPrefix(envelope.InstallDir, h.svc) {
		t.Errorf("installDir %q is outside the throwaway home %q", envelope.InstallDir, h.svc)
	}

	// Uninstalling the inactive version leaves the active one routing.
	h.mustRun(t, "uninstall", "nodejs", secondVer, "--yes")
	if _, err := os.Stat(filepath.Join(h.svc, "nodejs", secondVer)); !os.IsNotExist(err) {
		t.Errorf("the uninstalled version directory is still there (stat err = %v)", err)
	}
	if got := trimmed(h.runShim(t, "node", "--version").stdout); got != "v20.11.1" {
		t.Fatalf("removing the inactive version disturbed the active shim: %q", got)
	}

	// Uninstalling the active version is allowed, warns, and still exits 0.
	h.mustRun(t, "uninstall", "nodejs", firstVer, "--yes")
	if got := trimmed(h.mustRun(t, "current", "nodejs").stdout); got != "" {
		t.Errorf("after removing the last version `svc current nodejs` printed %q, want nothing", got)
	}
	if entries, err := os.ReadDir(filepath.Join(h.svc, "nodejs")); err == nil && len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("the nodejs store still holds %v after both uninstalls", names)
	}
	if _, err := os.Stat(filepath.Join(h.shims, exeName("node"))); !os.IsNotExist(err) {
		t.Errorf("the node shim outlived the last installed version (stat err = %v)", err)
	}
}

// TestDoctorRebuildsAMissingShim deletes a shim behind svc's back and asks
// doctor to notice. Startup self-healing is the feature; this is the check that
// it works from a separate process against real files, which is the only place
// it can fail.
//
// The assertion reads the JSON report instead of the exit code on purpose: a CI
// runner has its own node on PATH (`C:\Program Files\nodejs\` on the Windows
// image), so `system-conflicts` is legitimately Broken there and doctor exits 1
// for a reason that has nothing to do with the repair under test. What must
// hold everywhere is that the shim checks come back healthy and the shim works
// again afterwards.
func TestDoctorRebuildsAMissingShim(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "20.11.1"), "--yes")

	shim := filepath.Join(h.shims, exeName("node"))
	if err := os.Remove(shim); err != nil {
		t.Fatalf("removing the shim to simulate damage: %v", err)
	}

	res := h.run(t, "doctor", "--json")
	if res.code != 0 && res.code != 1 {
		t.Fatalf("svc doctor --json exited %d; stderr:\n%s", res.code, res.stderr)
	}
	var report struct {
		Checks []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"checks"`
		Repaired int `json:"repaired"`
		Broken   int `json:"broken"`
	}
	if err := json.Unmarshal([]byte(res.stdout), &report); err != nil {
		t.Fatalf("svc doctor --json is not JSON: %v\n%s", err, res.stdout)
	}
	states := map[string]string{}
	for _, c := range report.Checks {
		states[c.Name] = c.Status
	}
	for _, name := range []string{"shim-binary", "shims-on-path", "active-versions", "shims-config"} {
		switch states[name] {
		case "ok", "repaired":
		default:
			t.Errorf("doctor reports %s = %q, want ok or repaired; full report:\n%s", name, states[name], res.stdout)
		}
	}
	// Every other check has to be clean; only system-conflicts may be Broken on
	// a runner that ships its own copy of an SDK.
	for name, status := range states {
		if status == "broken" && name != "system-conflicts" {
			t.Errorf("doctor reports %s = broken; full report:\n%s", name, res.stdout)
		}
	}

	if _, err := os.Stat(shim); err != nil {
		t.Fatalf("doctor did not rebuild the deleted shim: %v", err)
	}
	if got := trimmed(h.runShim(t, "node", "--version").stdout); got != "v20.11.1" {
		t.Fatalf("the rebuilt shim printed %q, want v20.11.1", got)
	}
}
