//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"svc/internal/svclock"
)

// TestBareSvcPrintsHelpInsteadOfOpeningAWindow pins the promise the README makes
// and the one a terminal user notices first: `svc` with no arguments answers
// with help and exits. Opening a window here would hang a script forever, which
// is exactly the failure a unit test cannot see -- it never crosses a process
// boundary and never has a real argv[0].
func TestBareSvcPrintsHelpInsteadOfOpeningAWindow(t *testing.T) {
	h := newHome(t)
	res := h.run(t)
	if res.code != 0 {
		t.Fatalf("bare `svc` exited %d, want 0\nstderr:\n%s", res.code, res.stderr)
	}
	if !strings.Contains(res.stdout, "Usage") {
		t.Errorf("bare `svc` did not print help on stdout:\n%s", res.stdout)
	}
	if !strings.Contains(res.stdout, "svc installs, switches and manages") {
		t.Errorf("the help output lost the description that says what svc does:\n%s", res.stdout)
	}
}

// TestHelpFollowsTheLanguageFlag checks both catalogs end to end. The CLI
// resolves its catalog before building the command tree, so a regression here
// shows up as English text under --lang zh rather than as a missing key.
func TestHelpFollowsTheLanguageFlag(t *testing.T) {
	h := newHome(t)
	en := h.mustRun(t, "--lang", "en", "--help")
	if !strings.Contains(en.stdout, "Usage") {
		t.Errorf("--lang en help has no Usage line:\n%s", en.stdout)
	}
	zh := h.mustRun(t, "--lang", "zh", "--help")
	if strings.Contains(zh.stdout, "Usage:") {
		t.Errorf("--lang zh help still prints the English usage label:\n%s", zh.stdout)
	}
	if !strings.Contains(zh.stdout, "用法") && !strings.Contains(zh.stdout, "命令") {
		t.Errorf("--lang zh help carries no Chinese text:\n%s", zh.stdout)
	}
}

// TestExitCodesAreTheDocumentedOnes walks the numbers scripts key on. The text
// is localized and free to change; these numbers are not.
func TestExitCodesAreTheDocumentedOnes(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")

	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"unknown command is a usage error", []string{"no-such-command"}, 2},
		{"unknown sdk is not found", []string{"current", "no-such-sdk"}, 3},
		{"offline with an empty cache is not found", []string{"versions", "nodejs", "--offline"}, 3},
		{"a missing import path is not found", []string{"import", "nodejs", filepath.Join(h.root, "absent"), "--yes"}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if res := h.run(t, tc.args...); res.code != tc.want {
				t.Errorf("`svc %v` exited %d, want %d\nstdout:\n%s\nstderr:\n%s",
					tc.args, res.code, tc.want, res.stdout, res.stderr)
			}
		})
	}
}

// TestUnregisteredShimNameIsRefused is shim gap P4 seen from outside the
// process: a file in the shims directory whose name no SDK owns must fail
// loudly. Before the fix it fell through to the CLI and printed svc's own
// version with exit 0, so a CI probe asking `ruff --version` believed ruff was
// installed.
func TestUnregisteredShimNameIsRefused(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "20.11.1"), "--yes")

	copyExecutable(t, svcBin, filepath.Join(h.shims, exeName("not-a-real-tool")))
	res := h.runShim(t, "not-a-real-tool", "--version")
	if res.code == 0 {
		t.Fatalf("an unregistered shim name exited 0; stdout:\n%s", res.stdout)
	}
	if strings.Contains(res.stdout, "SDK version control") {
		t.Errorf("an unregistered shim name fell through to the CLI help:\n%s", res.stdout)
	}
}

// TestInitWritesTheRcFileAndTheShellHook checks the two files a Unix user's
// next terminal reads. Both are outside the SVC store, which is why nothing in
// the unit suite ever wrote them for real.
func TestInitWritesTheRcFileAndTheShellHook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows carries PATH in the registry, not in a shell rc")
	}
	h := newHome(t)
	h.mustRun(t, "init")

	rc := readFile(t, filepath.Join(h.root, ".svc.rc"))
	// The rc file spells the shims dir through $SVC_HOME so that migrating the
	// install path only has to rewrite one line.
	for _, want := range []string{`export SVC_HOME=`, "$SVC_HOME/shims"} {
		if !strings.Contains(rc, want) {
			t.Errorf("~/.svc.rc does not carry %q:\n%s", want, rc)
		}
	}
	profile := readFile(t, filepath.Join(h.root, ".bashrc"))
	if !strings.Contains(profile, ".svc.rc") {
		t.Errorf("~/.bashrc never sources ~/.svc.rc:\n%s", profile)
	}
}

// TestNoWaitFailsWhileAnotherProcessHoldsTheLock takes the real operation lock
// in this process and then asks the binary to mutate with --no-wait. The lock is
// cross-process by design; a test that holds it in the same process as the
// writer proves nothing, so the writer here is a child.
func TestNoWaitFailsWhileAnotherProcessHoldsTheLock(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "20.11.1"), "--yes")
	version := trimmed(h.mustRun(t, "current", "nodejs").stdout)

	held, err := svclock.TryAcquire(h.svc)
	if err != nil {
		t.Fatalf("taking the operation lock in the test process: %v", err)
	}
	defer held.Release()

	res := h.run(t, "switch", "nodejs", version, "--yes", "--no-wait")
	if res.code != 7 {
		t.Fatalf("`svc switch --no-wait` against a held lock exited %d, want 7\nstdout:\n%s\nstderr:\n%s",
			res.code, res.stdout, res.stderr)
	}

	// Releasing must let the same command through, or the lock is leaking.
	held.Release()
	h.mustRun(t, "switch", "nodejs", version, "--yes", "--no-wait")
}

// TestStoreStaysInsideTheThrowawayHome is the suite's own safety net: after a
// full mutation run, nothing may have been written to the developer's real
// store. It reads the environment the children ran with rather than trusting
// that the override worked.
func TestStoreStaysInsideTheThrowawayHome(t *testing.T) {
	h := newHome(t)
	h.mustRun(t, "init")
	h.mustRun(t, "import", "nodejs", fakeNodeSDK(t, "20.11.1"), "--yes")

	dir := trimmed(h.mustRun(t, "dir", "nodejs").stdout)
	if !strings.HasPrefix(dir, h.root) {
		t.Fatalf("`svc dir nodejs` = %q, which is outside the throwaway home %q", dir, h.root)
	}
	if _, err := os.Stat(filepath.Join(h.svc, "config.json")); err != nil {
		t.Fatalf("the throwaway store has no config.json: %v", err)
	}
}

// TestSourceBuildReportsTheDevSentinel is the check whose absence let a stale
// committed version ship through every source build: the binary this suite
// compiles is exactly what a developer or an agent gets from a bare `go build`,
// and it must self-identify as a dev build, not as some old release. The
// committed about.json carries 0.0.0-dev and only the packaging scripts stamp
// a real version, so a regression here means someone committed a release
// number back into about.json -- which is what made `svc version` print 2.0.0
// from current main and trip the agent skill's "below 3.0.0 -> stop" rule.
func TestSourceBuildReportsTheDevSentinel(t *testing.T) {
	h := newHome(t)
	res := h.mustRun(t, "version")
	if got := trimmed(res.stdout); got != "svc 0.0.0-dev" {
		t.Errorf("a source-built binary reported %q, want the dev sentinel `svc 0.0.0-dev`", got)
	}
}
