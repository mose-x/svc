package pkgmgr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"svc/internal/config"
	"svc/internal/sdk"
)

const testPythonVersion = "3.13.14"

// newPythonTestService builds a Service rooted at a temp SVC home with the
// given python version active ("" = none) and returns the scoped bin directory
// the fake interpreter and pip launcher go into. PATH is scrubbed to that
// directory the same way newInstallTestService scrubs it for Node.js, so a
// missing fake never resolves to a host binary.
func newPythonTestService(t *testing.T, pythonVersion string) (*Service, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	cfg.SetHomeDir(home)
	registry := sdk.NewRegistry(cfg, nil)
	binDir := filepath.Join(home, "fakebin")
	if pythonVersion != "" {
		if err := cfg.SetActiveVersion("python", pythonVersion); err != nil {
			t.Fatalf("SetActiveVersion: %v", err)
		}
		fetcher := registry.Get(sdk.Python)
		if fetcher == nil {
			t.Fatal("the registry has no python fetcher")
		}
		// The archive's own layout comes from the fetcher (python/bin on Unix,
		// python on Windows); seeding anything else leaves the scoped PATH
		// pointing at an empty directory and every assertion after it measures
		// nothing.
		binDir = cfg.SdkVersionDir("python", pythonVersion)
		for _, rel := range fetcher.GetBinDirs() {
			if rel != "" {
				binDir = filepath.Join(binDir, rel)
			}
		}
	}
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("MkdirAll binDir: %v", err)
	}
	t.Setenv("PATH", binDir)
	return New(cfg, registry, nil), binDir
}

// fakePythonRecording writes a python that answers every call and records the
// arguments it was given into marker, so a test can pin which module a call
// went through -- and can tell a refusal that ran nothing mutating from one
// that only says it did.
func fakePythonRecording(t *testing.T, dir, marker string) {
	t.Helper()
	win := "@echo off\r\n> \"" + marker + "\" echo %*\r\nexit /b 0\r\n"
	unix := "#!/bin/sh\nprintf '%s' \"$*\" > \"" + marker + "\"\nexit 0\n"
	writeFakeTool(t, dir, "python", win, unix)
}

// fakePythonWithoutPip is fakePythonRecording with the pip probe removed: a
// `-m pip --version` (or, on Unix, a pip launcher) that fails is the
// Python-without-pip the install button exists for. On Windows the probe goes
// through the interpreter, so a fake that answered it would report pip as
// installed and the bootstrap under test would never run.
func fakePythonWithoutPip(t *testing.T, dir, marker string) {
	t.Helper()
	win := "@echo off\r\n" +
		"if \"%1 %2 %3\"==\"-m pip --version\" exit /b 1\r\n" +
		"> \"" + marker + "\" echo %*\r\nexit /b 0\r\n"
	unix := "#!/bin/sh\n" +
		"if [ \"$1 $2 $3\" = \"-m pip --version\" ]; then exit 1; fi\n" +
		"printf '%s' \"$*\" > \"" + marker + "\"\nexit 0\n"
	writeFakeTool(t, dir, "python", win, unix)
}

// TestDetectPipThroughALauncherThatNeedsSystemUtilities is the regression for
// the reported bug. pip on Unix is a /bin/sh script that runs realpath and
// dirname before it can exec its own interpreter, and a probe whose PATH holds
// nothing but the SDK's bin directory finds neither: the script exits 126,
// detection reports pip as missing, and the GUI puts an install button on a
// card that has pip 26 sitting in it. The wrapper below is the shape
// python-build-standalone ships.
func TestDetectPipThroughALauncherThatNeedsSystemUtilities(t *testing.T) {
	if config.IsWindows() {
		t.Skip("the Unix pip launcher is a shell script; Windows probes python -m pip, which needs no shell utilities")
	}
	s, binDir := newPythonTestService(t, testPythonVersion)
	writeFakeTool(t, binDir, "pip", "",
		"#!/bin/sh\n"+
			"here=$(dirname -- \"$(realpath -- \"$0\")\")\n"+
			// The real launcher execs the interpreter it just resolved, so a
			// failed resolution is a failed probe rather than a version string
			// with a hole in it. Mirror that: exit the way a shell exits when
			// the command it wanted was not on PATH.
			"[ -n \"$here\" ] || exit 126\n"+
			"echo \"pip 26.1.2 from $here/site-packages/pip (python 3.13)\"\n")

	managers := s.GetPackageManagers("python")
	if len(managers) != 1 {
		t.Fatalf("GetPackageManagers(python) = %+v, want exactly one entry", managers)
	}
	if !managers[0].Installed {
		t.Fatalf("pip = %+v, want installed: the probe must reach the system utilities the launcher calls", managers[0])
	}
	if managers[0].Version != "26.1.2" {
		t.Errorf("pip version = %q, want 26.1.2", managers[0].Version)
	}
}

// TestPipProbeMatchesThePlatform keeps the probe the card shows and the probe
// install asks about in one place: they must agree, or a card can report pip
// as missing while install refuses because pip is there.
func TestPipProbeMatchesThePlatform(t *testing.T) {
	cmd, args := pipProbe()
	if config.IsWindows() {
		if cmd != "python" || strings.Join(args, " ") != "-m pip --version" {
			t.Errorf("pipProbe() = %q %v, want the interpreter module form", cmd, args)
		}
		return
	}
	if cmd != "pip" || strings.Join(args, " ") != "--version" {
		t.Errorf("pipProbe() = %q %v, want the launcher form", cmd, args)
	}
}

// TestInstallPipBootstrapsAMissingPip covers the case the install button
// exists for: an active Python with no pip in it. The bootstrap goes through
// the standard library, which needs no network and no registry.
func TestInstallPipBootstrapsAMissingPip(t *testing.T) {
	s, binDir := newPythonTestService(t, testPythonVersion)
	marker := markerFile(t)
	fakePythonWithoutPip(t, binDir, marker)

	if err := s.InstallPackageManager("pip"); err != nil {
		t.Fatalf("InstallPackageManager(pip) = %v, want the ensurepip bootstrap", err)
	}
	if got, want := readMarkerText(t, marker), "-m ensurepip --upgrade"; got != want {
		t.Errorf("python ran %q, want %q", got, want)
	}
}

// TestInstallPipRefusesWhilePipIsThere pins the other half: with pip present
// there is nothing to fetch, and the refusal must run nothing -- an ensurepip
// over an updated pip would trade it for the older wheel the interpreter
// bundles.
func TestInstallPipRefusesWhilePipIsThere(t *testing.T) {
	s, binDir := newPythonTestService(t, testPythonVersion)
	marker := markerFile(t)
	fakePythonRecording(t, binDir, marker)
	writeFakeTool(t, binDir, "pip",
		"@echo off\r\necho pip 26.1.2 from C:\\svc (python 3.13)\r\nexit /b 0\r\n",
		"#!/bin/sh\necho 'pip 26.1.2 from /svc (python 3.13)'\nexit 0\n")

	err := s.InstallPackageManager("pip")
	if err == nil || !strings.HasPrefix(err.Error(), "[svc:pm-bundled]") {
		t.Fatalf("InstallPackageManager(pip) = %v, want a pm-bundled marker", err)
	}
	if strings.Contains(err.Error(), "need-sdk") {
		t.Errorf("InstallPackageManager(pip) = %v; blaming a missing SDK on a machine that has Python is the bug", err)
	}
	// The invariant is that nothing *mutating* ran. On Windows the presence
	// probe itself is `python -m pip --version`, so the marker legitimately
	// holds that; what must never appear is the bootstrap.
	if got := readMarkerText(t, marker); strings.Contains(got, "ensurepip") {
		t.Errorf("python ran %q; a refusal must not bootstrap over an existing pip", got)
	}
}

// TestInstallPipNeedsPython keeps the honest refusal: with no active Python
// there is nothing to bootstrap into, and that is what need-sdk means.
func TestInstallPipNeedsPython(t *testing.T) {
	s, _ := newPythonTestService(t, "")
	err := s.InstallPackageManager("pip")
	if err == nil || !strings.HasPrefix(err.Error(), "[svc:need-sdk]") {
		t.Fatalf("InstallPackageManager(pip) = %v, want a need-sdk marker", err)
	}
}

// TestInstallNpmReportsBundledNotAMissingSdk covers the same wrong-answer bug
// on the Node.js side: npm ships inside every Node.js, so an active Node.js
// must not be answered with "install Node.js first".
func TestInstallNpmReportsBundledNotAMissingSdk(t *testing.T) {
	s, _ := newInstallTestService(t, "22.11.0")
	err := s.InstallPackageManager("npm")
	if err == nil || !strings.HasPrefix(err.Error(), "[svc:pm-bundled]") {
		t.Fatalf("InstallPackageManager(npm) = %v, want a pm-bundled marker", err)
	}
	if !strings.Contains(err.Error(), `"sdk":"Node.js"`) {
		t.Errorf("InstallPackageManager(npm) = %v; the marker must name the SDK that ships it", err)
	}
}

// readMarkerText returns the trimmed contents of marker, or "" when the fake
// never ran. The pkgmgr tests have no reader of their own; the CLI package's
// readMarker is the same idea in a package that cannot be imported from here.
func readMarkerText(t *testing.T, marker string) string {
	t.Helper()
	raw, err := os.ReadFile(marker)
	if err != nil {
		if os.IsNotExist(err) {
			return ""
		}
		t.Fatalf("read the marker %s: %v", marker, err)
	}
	return strings.TrimSpace(string(raw))
}
