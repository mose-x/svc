//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// runIn is runWith with the child's working directory set to dir: a project
// test has to stand inside a repository, which is the one thing the shared
// harness does not vary (it always runs in the throwaway home's root).
func runIn(t *testing.T, h *home, dir, bin string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = h.env
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("running %s %v in %s: %v\nstderr:\n%s", filepath.Base(bin), args, dir, err, res.stderr)
		}
		res.code = exit.ExitCode()
	}
	return res
}

// TestProjectPinGovernsTheShim is the process-level half of project-scoped
// versions: the pin is written by the real binary, and a real shim invocation
// resolves it from the working directory.
//
// It covers the four answers a user can get from one directory chain:
//   - outside the project the globally active version runs;
//   - inside it the pinned version runs;
//   - a pin naming a version that is not installed refuses to run (never
//     silently falls back to the global version);
//   - unsetting the pin goes back to the global version.
func TestProjectPinGovernsTheShim(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")

	// older is installed first, global second, so global is the globally
	// active version and older is only a project candidate.
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "20.11.1"), "--yes")
	older := trimmed(h.mustRun(t, "current", "nodejs").stdout)
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "22.1.0"), "--yes")
	global := trimmed(h.mustRun(t, "current", "nodejs").stdout)
	if older == global {
		t.Fatalf("the two imports did not produce two versions (%q, %q)", older, global)
	}

	repo := filepath.Join(h.root, "repo")
	sub := filepath.Join(repo, "sub")
	for _, dir := range []string{filepath.Join(repo, ".git"), sub} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	nodeShim := filepath.Join(h.shims, exeName("node"))

	// Before any pin, the repo has no say: the global version runs.
	if got := trimmed(runIn(t, h, sub, nodeShim, "--version").stdout); got != "v"+global {
		t.Fatalf("before pinning, the shim in the repo printed %q, want the global v%s", got, global)
	}

	// `svc use` with no .svc.toml anywhere creates one in the working
	// directory (7.2) and pins the installed version there.
	res := runIn(t, h, sub, svcBin, "use", "nodejs", older, "--yes")
	if res.code != 0 {
		t.Fatalf("svc use = exit %d\nstdout:\n%s\nstderr:\n%s", res.code, res.stdout, res.stderr)
	}
	if got := readFile(t, filepath.Join(sub, ".svc.toml")); got != "nodejs = \""+older+"\"\n" {
		t.Fatalf(".svc.toml = %q, want the pin written in the working directory", got)
	}

	// Inside the project the shim runs the pin; the repository root, which has
	// no file, and the home directory still get the global version.
	if got := trimmed(runIn(t, h, sub, nodeShim, "--version").stdout); got != "v"+older {
		t.Fatalf("the shim inside the project printed %q, want the pinned v%s", got, older)
	}
	if got := trimmed(runIn(t, h, repo, nodeShim, "--version").stdout); got != "v"+global {
		t.Fatalf("the repository root (no .svc.toml there) printed %q, want the global v%s", got, global)
	}
	if got := trimmed(runIn(t, h, h.root, nodeShim, "--version").stdout); got != "v"+global {
		t.Fatalf("outside the project the shim printed %q, want the global v%s", got, global)
	}

	// The read commands keep their global answer unless --project is given.
	if got := trimmed(runIn(t, h, sub, svcBin, "current", "nodejs").stdout); got != global {
		t.Errorf("svc current nodejs = %q inside a pinned project, want the global %q (--project is the opt-in)", got, global)
	}
	if got := trimmed(runIn(t, h, sub, svcBin, "current", "nodejs", "--project").stdout); got != older {
		t.Errorf("svc current nodejs --project = %q, want the pinned %q", got, older)
	}

	// The project is registered for the window, with the pin visible.
	list := runIn(t, h, h.root, svcBin, "project", "list", "--json")
	if list.code != 0 {
		t.Fatalf("svc project list --json = exit %d\nstderr:\n%s", list.code, list.stderr)
	}
	var views []struct {
		Path    string            `json:"path"`
		HasFile bool              `json:"hasFile"`
		Pins    map[string]string `json:"pins"`
	}
	if err := json.Unmarshal([]byte(list.stdout), &views); err != nil {
		t.Fatalf("svc project list --json is not JSON: %v\n%s", err, list.stdout)
	}
	wantPath := sub
	if resolved, err := filepath.EvalSymlinks(sub); err == nil {
		// macOS: the child's os.Getwd() reports /private/var where the test
		// knows /var; the registry holds the canonical directory.
		wantPath = resolved
	}
	if len(views) != 1 || views[0].Path != wantPath || !views[0].HasFile || views[0].Pins["nodejs"] != older {
		t.Fatalf("registered projects = %+v, want the pinned directory %s", views, sub)
	}

	// A .svc.toml at the repository root governs a subdirectory that has none,
	// and a pin written from below updates that one file instead of adding one.
	if err := os.Remove(filepath.Join(sub, ".svc.toml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, ".svc.toml"), "nodejs = \""+older+"\"\n")
	if got := trimmed(runIn(t, h, sub, nodeShim, "--version").stdout); got != "v"+older {
		t.Fatalf("the repo-root pin did not govern its subdirectory: %q", got)
	}
	if res := runIn(t, h, sub, svcBin, "use", "nodejs", global, "--yes"); res.code != 0 {
		t.Fatalf("svc use from a subdirectory = exit %d\nstderr:\n%s", res.code, res.stderr)
	}
	if got := readFile(t, filepath.Join(repo, ".svc.toml")); got != "nodejs = \""+global+"\"\n" {
		t.Fatalf("the repo-root .svc.toml = %q, want the subdirectory's use to update it", got)
	}
	if _, err := os.Stat(filepath.Join(sub, ".svc.toml")); !os.IsNotExist(err) {
		t.Errorf("svc use from a subdirectory created another .svc.toml (stat err = %v)", err)
	}
	if got := trimmed(runIn(t, h, sub, nodeShim, "--version").stdout); got != "v"+global {
		t.Fatalf("after re-pinning to the global version the shim printed %q", got)
	}

	// A pin naming a version that is not installed is a hard error, never a
	// silent fallback to the global version.
	writeFile(t, filepath.Join(repo, ".svc.toml"), "nodejs = \"19.0.0\"\n")
	refused := runIn(t, h, sub, nodeShim, "--version")
	if refused.code == 0 {
		t.Fatalf("the shim ran a missing pinned version: stdout %q", refused.stdout)
	}
	if !strings.Contains(refused.stderr, "svc install nodejs 19.0.0") {
		t.Errorf("stderr = %q, want the exact install command", refused.stderr)
	}
	if res := runIn(t, h, sub, svcBin, "use", "nodejs", "19.0.0", "--yes"); res.code == 0 {
		t.Errorf("svc use accepted an uninstalled version (exit 0)\n%s", res.stdout)
	}

	// Unsetting the pin returns the directory to the global version.
	if res := runIn(t, h, sub, svcBin, "use", "nodejs", "--unset", "--yes"); res.code != 0 {
		t.Fatalf("svc use --unset = exit %d\nstderr:\n%s", res.code, res.stderr)
	}
	if got := trimmed(runIn(t, h, sub, nodeShim, "--version").stdout); got != "v"+global {
		t.Fatalf("after unsetting the pin the shim printed %q, want the global v%s", got, global)
	}

	// Unregistering leaves the repository file alone.
	if res := runIn(t, h, h.root, svcBin, "project", "remove", repo, "--yes"); res.code != 0 {
		t.Fatalf("svc project remove = exit %d\nstderr:\n%s", res.code, res.stderr)
	}
	if _, err := os.Stat(filepath.Join(repo, ".svc.toml")); err != nil {
		t.Errorf("svc project remove deleted the repository's .svc.toml: %v", err)
	}
}
