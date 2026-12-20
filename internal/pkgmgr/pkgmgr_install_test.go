package pkgmgr

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"svc/internal/config"
	"svc/internal/sdk"
)

// Fake executable bodies. Windows uses .cmd batch scripts (found by
// resolveInPath's .cmd probe and executed via cmd.exe by os/exec); Unix uses
// #!/bin/sh scripts.

const (
	corepackOKWin   = "@echo off\r\nexit /b 0\r\n"
	corepackOKUnix  = "#!/bin/sh\nexit 0\n"
	corepackFailWin = "@echo off\r\necho corepack-fail-text\r\nexit /b 1\r\n"
	corepackFailUx  = "#!/bin/sh\necho corepack-fail-text\nexit 1\n"
	// Fails only on `prepare`, mimicking the pnpm registry signing-key
	// rotation that breaks corepack <= 0.29.4 ("Cannot find matching keyid").
	corepackPrepareFailWin = "@echo off\r\n" +
		"if \"%1\"==\"prepare\" (\r\n" +
		"  echo Cannot find matching keyid\r\n" +
		"  exit /b 1\r\n" +
		")\r\nexit /b 0\r\n"
	corepackPrepareFailUx = "#!/bin/sh\n" +
		"if [ \"$1\" = \"prepare\" ]; then\n" +
		"  echo \"Cannot find matching keyid\"\n" +
		"  exit 1\n" +
		"fi\nexit 0\n"
	// Fails only on `enable`; update flows must never call enable.
	corepackEnableFailWin = "@echo off\r\n" +
		"if \"%1\"==\"enable\" (\r\n" +
		"  echo enable-fail-text\r\n" +
		"  exit /b 1\r\n" +
		")\r\nexit /b 0\r\n"
	corepackEnableFailUx = "#!/bin/sh\n" +
		"if [ \"$1\" = \"enable\" ]; then\n" +
		"  echo enable-fail-text\n" +
		"  exit 1\n" +
		"fi\nexit 0\n"
	npmFailWin   = "@echo off\r\necho npm-fail-text\r\nexit /b 1\r\n"
	npmFailUnix  = "#!/bin/sh\necho npm-fail-text\nexit 1\n"
	failToolWin  = "@echo off\r\necho some-fail-text\r\nexit /b 1\r\n"
	failToolUnix = "#!/bin/sh\necho some-fail-text\nexit 1\n"
	longOutWin   = "@echo off\r\nfor /L %%i in (1,1,60) do echo 0123456789\r\nexit /b 1\r\n"
	longOutUnix  = "#!/bin/sh\ni=0\nwhile [ $i -lt 60 ]; do echo 0123456789; i=$((i+1)); done\nexit 1\n"
)

// newInstallTestService builds a Service rooted at a temp SVC home with the
// given nodejs version active ("" = none). binDir is the scoped node bin
// directory where fake corepack/npm executables go. PATH is scrubbed to
// binDir so a missing fake never resolves to a host binary.
func newInstallTestService(t *testing.T, nodeVersion string) (*Service, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatalf("NewConfig: %v", err)
	}
	cfg.SetHomeDir(home)
	binDir := filepath.Join(home, "fakebin")
	if nodeVersion != "" {
		if err := cfg.SetActiveVersion("nodejs", nodeVersion); err != nil {
			t.Fatalf("SetActiveVersion: %v", err)
		}
		binDir = cfg.SdkVersionDir("nodejs", nodeVersion)
		if !config.IsWindows() {
			binDir = filepath.Join(binDir, "bin") // NodejsFetcher.GetBinDirs()
		}
	}
	if err := os.MkdirAll(binDir, 0755); err != nil {
		t.Fatalf("MkdirAll binDir: %v", err)
	}
	t.Setenv("PATH", binDir)
	return New(cfg, sdk.NewRegistry(cfg, nil), nil), binDir
}

// writeFakeTool writes a fake executable named name into dir: a .cmd batch
// script on Windows, a #!/bin/sh script elsewhere.
func writeFakeTool(t *testing.T, dir, name, winBody, unixBody string) {
	t.Helper()
	if config.IsWindows() {
		path := filepath.Join(dir, name+".cmd")
		if err := os.WriteFile(path, []byte(winBody), 0644); err != nil {
			t.Fatalf("write fake %s: %v", name, err)
		}
		return
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(unixBody), 0755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

// fakeNpmOK writes an npm fake that succeeds and touches marker so tests can
// assert whether the npm fallback actually ran.
func fakeNpmOK(t *testing.T, dir, marker string) {
	t.Helper()
	win := "@echo off\r\necho ran > \"" + marker + "\"\r\nexit /b 0\r\n"
	unix := "#!/bin/sh\necho ran > \"" + marker + "\"\nexit 0\n"
	writeFakeTool(t, dir, "npm", win, unix)
}

func markerFile(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "npm-ran")
}

func assertMarker(t *testing.T, marker string, wantPresent bool) {
	t.Helper()
	_, err := os.Stat(marker)
	if wantPresent && err != nil {
		t.Fatalf("expected npm fallback to run (marker %s missing)", marker)
	}
	if !wantPresent && err == nil {
		t.Fatalf("npm fallback ran unexpectedly (marker %s present)", marker)
	}
}

func TestInstallPackageManager_Guards(t *testing.T) {
	s, _ := newInstallTestService(t, "")
	for _, name := range []string{"pnpm", "yarn", "cnpm", "nrm", "corepack"} {
		err := s.InstallPackageManager(name)
		if err == nil || !strings.HasPrefix(err.Error(), "[svc:need-sdk]") {
			t.Errorf("InstallPackageManager(%q) = %v; want need-sdk marker", name, err)
		}
	}
	if err := s.InstallPackageManager("bogus"); err == nil || !strings.HasPrefix(err.Error(), "[svc:unknown-package-manager]") {
		t.Errorf("InstallPackageManager(bogus) = %v; want unknown-package-manager marker", err)
	}
	if err := s.UpdatePackageManager("bogus"); err == nil || !strings.HasPrefix(err.Error(), "[svc:unknown-package-manager]") {
		t.Errorf("UpdatePackageManager(bogus) = %v; want unknown-package-manager marker", err)
	}
}

func TestInstallPnpm_CorepackSuccess_NoFallback(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackOKWin, corepackOKUnix)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil", err)
	}
	assertMarker(t, marker, false)
}

// The reported bug: corepack prepare fails signature verification
// ("Cannot find matching keyid") because corepack 0.29.4 predates the pnpm
// registry key rotation. Must fall back to npm install -g.
func TestInstallPnpm_PrepareFails_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackPrepareFailWin, corepackPrepareFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

func TestInstallPnpm_EnableFails_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackFailWin, corepackFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

func TestInstallYarn_PrepareFails_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackPrepareFailWin, corepackPrepareFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("yarn"); err != nil {
		t.Fatalf("InstallPackageManager(yarn) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

// Node >= 25 no longer ships corepack: the missing binary must fall back.
func TestInstallPnpm_NoCorepackBinary_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "25.0.0")
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

func TestInstallPnpm_AllFail_SurfacesExecFailedMarker(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackPrepareFailWin, corepackPrepareFailUx)
	writeFakeTool(t, binDir, "npm", npmFailWin, npmFailUnix)
	err := s.InstallPackageManager("pnpm")
	if err == nil {
		t.Fatal("InstallPackageManager(pnpm) = nil; want error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "[svc:exec-failed]") {
		t.Fatalf("error = %q; want exec-failed marker", msg)
	}
	if !strings.Contains(msg, "npm-fail-text") {
		t.Fatalf("error = %q; want final fallback output in detail", msg)
	}
}

func TestInstallPnpm_OldNode_UsesNpmDirectly(t *testing.T) {
	s, binDir := newInstallTestService(t, "14.17.0")
	writeFakeTool(t, binDir, "corepack", corepackFailWin, corepackFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil", err)
	}
	assertMarker(t, marker, true)
}

// Update must not run `corepack enable`; the enable-failing fake would
// trigger the npm fallback if enable were attempted.
func TestUpdatePnpm_CorepackSuccess_NoFallback(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackEnableFailWin, corepackEnableFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.UpdatePackageManager("pnpm"); err != nil {
		t.Fatalf("UpdatePackageManager(pnpm) = %v; want nil", err)
	}
	assertMarker(t, marker, false)
}

func TestUpdatePnpm_PrepareFails_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "corepack", corepackPrepareFailWin, corepackPrepareFailUx)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.UpdatePackageManager("pnpm"); err != nil {
		t.Fatalf("UpdatePackageManager(pnpm) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

func TestUpdatePnpm_NoCorepack_FallsBackToNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "25.0.0")
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.UpdatePackageManager("pnpm"); err != nil {
		t.Fatalf("UpdatePackageManager(pnpm) = %v; want nil via npm fallback", err)
	}
	assertMarker(t, marker, true)
}

func TestRunScopedCommand_FailureSurfacesExecFailedMarker(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "failtool", failToolWin, failToolUnix)
	err := s.runScopedCommand("failtool", sdk.NodeJS, "arg1")
	if err == nil {
		t.Fatal("runScopedCommand = nil; want error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "[svc:exec-failed]") {
		t.Fatalf("error = %q; want exec-failed marker", msg)
	}
	if !strings.Contains(msg, `"cmd":"failtool arg1"`) {
		t.Fatalf("error = %q; want cmd param", msg)
	}
	if !strings.Contains(msg, "some-fail-text") {
		t.Fatalf("error = %q; want output tail in detail", msg)
	}
}

func TestRunScopedCommand_OutputTailTruncated(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "longtool", longOutWin, longOutUnix)
	err := s.runScopedCommand("longtool", sdk.NodeJS)
	if err == nil {
		t.Fatal("runScopedCommand = nil; want error")
	}
	msg := err.Error()
	if !strings.Contains(msg, `"detail":"...`) || !strings.HasSuffix(msg, "0123456789\"}") {
		t.Fatalf("error = %q; want truncated tail with ... prefix ending in repeated digits", msg)
	}
	if len(msg) > 1200 {
		t.Fatalf("error length = %d; want bounded detail", len(msg))
	}
}

func TestRunScopedCommand_MissingBinary(t *testing.T) {
	s, _ := newInstallTestService(t, "23.0.0")
	err := s.runScopedCommand("no-such-tool-xyz", sdk.NodeJS)
	if err == nil {
		t.Fatal("runScopedCommand = nil; want error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "[svc:exec-failed]") {
		t.Fatalf("error = %q; want exec-failed marker", msg)
	}
	if !strings.Contains(msg, "not found") {
		t.Fatalf("error = %q; want not-found detail", msg)
	}
}

func TestRunScopedCommand_Timeout(t *testing.T) {
	s, _ := newInstallTestService(t, "23.0.0")
	s.newCommandContext = func() (context.Context, context.CancelFunc) {
		return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	}
	err := s.runScopedCommand("anytool", sdk.NodeJS)
	if err == nil {
		t.Fatal("runScopedCommand = nil; want timeout error")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "[svc:exec-failed]") {
		t.Fatalf("error = %q; want exec-failed marker", msg)
	}
	if !strings.Contains(msg, "timed out") {
		t.Fatalf("error = %q; want timed out detail", msg)
	}
}

func TestInstallCnpm_PinsChinaMirrorRegistry(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	marker := markerFile(t)
	writeFakeNpmRecord(t, binDir, marker)
	if err := s.InstallPackageManager("cnpm"); err != nil {
		t.Fatalf("InstallPackageManager(cnpm) = %v", err)
	}
	if got := readMarker(t, marker); got != "install -g cnpm --registry=https://registry.npmmirror.com" {
		t.Fatalf("npm argv = %q; want pinned mirror registry", got)
	}
}

func TestUpdateCnpm_PinsChinaMirrorRegistry(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	marker := markerFile(t)
	writeFakeNpmRecord(t, binDir, marker)
	if err := s.UpdatePackageManager("cnpm"); err != nil {
		t.Fatalf("UpdatePackageManager(cnpm) = %v", err)
	}
	if got := readMarker(t, marker); got != "install -g cnpm@latest --registry=https://registry.npmmirror.com" {
		t.Fatalf("npm argv = %q; want pinned mirror registry", got)
	}
}

func TestInstallNrm_UsesNpm(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	marker := markerFile(t)
	writeFakeNpmRecord(t, binDir, marker)
	if err := s.InstallPackageManager("nrm"); err != nil {
		t.Fatalf("InstallPackageManager(nrm) = %v", err)
	}
	if got := readMarker(t, marker); got != "install -g nrm" {
		t.Fatalf("npm argv = %q; want install -g nrm", got)
	}
}

func TestInstallCorepack_NoEnable(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	marker := markerFile(t)
	writeFakeNpmRecord(t, binDir, marker)
	if err := s.InstallPackageManager("corepack"); err != nil {
		t.Fatalf("InstallPackageManager(corepack) = %v", err)
	}
	got := readMarker(t, marker)
	if got != "install -g corepack" || strings.Contains(got, "enable") {
		t.Fatalf("npm argv = %q; want bare install without enable", got)
	}
}

func TestGetPackageManagers_NodeJS_SixCards(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	for _, name := range []string{"npm", "yarn", "pnpm", "cnpm", "nrm"} {
		writeFakeTool(t, binDir, name,
			"@echo off\r\necho 1.2.3\r\nexit /b 0\r\n",
			"#!/bin/sh\necho 1.2.3\n")
	}
	got := s.GetPackageManagers("nodejs")
	if len(got) != 6 {
		t.Fatalf("GetPackageManagers returned %d cards; want 6", len(got))
	}
	wantNames := []string{"npm", "yarn", "pnpm", "cnpm", "nrm", "corepack"}
	for i, pm := range got {
		if pm.Name != wantNames[i] {
			t.Fatalf("card %d = %q; want %q", i, pm.Name, wantNames[i])
		}
		if pm.Name == "corepack" {
			if pm.Installed {
				t.Fatal("corepack card installed despite missing binary")
			}
			continue
		}
		if !pm.Installed || pm.Version != "1.2.3" {
			t.Fatalf("%s card = %+v; want installed v1.2.3", pm.Name, pm)
		}
	}
}

// writeFakeCorepackRecord records every corepack invocation (one line per
// call) into marker, failing only on `prepare` (the signing-key scenario).
func writeFakeCorepackRecord(t *testing.T, dir, marker string) {
	t.Helper()
	win := "@echo off\r\n" +
		"echo %* >> \"" + marker + "\"\r\n" +
		"if \"%1\"==\"prepare\" exit /b 1\r\n" +
		"exit /b 0\r\n"
	unix := "#!/bin/sh\n" +
		"echo \"$@\" >> \"" + marker + "\"\n" +
		"if [ \"$1\" = \"prepare\" ]; then exit 1; fi\n" +
		"exit 0\n"
	writeFakeTool(t, dir, "corepack", win, unix)
}

// A successful `corepack enable` leaves pnpm shims in the node dir; when
// prepare then fails, the npm fallback must not hit EEXIST — the flow has
// to run `corepack disable pnpm` first.
func TestInstallPnpm_DisablesCorepackBeforeNpmFallback(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	cpMarker := markerFile(t)
	writeFakeCorepackRecord(t, binDir, cpMarker)
	npmMarker := markerFile(t)
	fakeNpmOK(t, binDir, npmMarker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v", err)
	}
	calls := readMarker(t, cpMarker)
	enableIdx := strings.Index(calls, "enable")
	// Node 23.0.0 pins pnpm to major 9 (no node:sqlite yet).
	prepareIdx := strings.Index(calls, "prepare pnpm@9 --activate")
	disableIdx := strings.Index(calls, "disable pnpm")
	if enableIdx < 0 || prepareIdx < 0 || disableIdx < 0 {
		t.Fatalf("corepack calls = %q; want enable, prepare and disable", calls)
	}
	if !(enableIdx < prepareIdx && prepareIdx < disableIdx) {
		t.Fatalf("corepack calls out of order: %q", calls)
	}
	assertMarker(t, npmMarker, true)
}

// On Windows, npm global installs ship both an extensionless POSIX wrapper
// and a real .cmd launcher. Detection must prefer the launcher, otherwise
// cards show shim noise or fail to execute the wrapper entirely.
func TestGetPackageManagers_WindowsPrefersCmdLauncher(t *testing.T) {
	if !config.IsWindows() {
		t.Skip("extension probing order is Windows-specific")
	}
	s, binDir := newInstallTestService(t, "23.0.0")
	// pnpm: bare wrapper is a trap, the .cmd launcher works.
	if err := os.WriteFile(filepath.Join(binDir, "pnpm"), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
		t.Fatal(err)
	}
	writeFakeTool(t, binDir, "pnpm", "@echo off\r\necho 9.15.0\r\nexit /b 0\r\n", "")
	// yarn: launcher prints a noise line before the semver line.
	writeFakeTool(t, binDir, "yarn", "@echo off\r\necho ! corepack warning\r\necho 4.18.0\r\nexit /b 0\r\n", "")

	got := s.GetPackageManagers("nodejs")
	versions := map[string]string{}
	for _, pm := range got {
		versions[pm.Name] = pm.Version
		if pm.Name == "pnpm" || pm.Name == "yarn" {
			if !pm.Installed {
				t.Fatalf("%s card not installed despite launcher present", pm.Name)
			}
		}
	}
	if versions["pnpm"] != "9.15.0" {
		t.Fatalf("pnpm version = %q; want 9.15.0 from the .cmd launcher", versions["pnpm"])
	}
	if versions["yarn"] != "4.18.0" {
		t.Fatalf("yarn version = %q; want 4.18.0 (noise line filtered)", versions["yarn"])
	}
}

func TestHasScopedCommand(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	if s.hasScopedCommand("corepack", sdk.NodeJS) {
		t.Fatal("hasScopedCommand(corepack) = true with an empty bin dir")
	}
	writeFakeTool(t, binDir, "corepack", corepackOKWin, corepackOKUnix)
	if !s.hasScopedCommand("corepack", sdk.NodeJS) {
		t.Fatal("hasScopedCommand(corepack) = false with the fake on disk")
	}
	if s.hasScopedCommand("pnpm", sdk.NodeJS) {
		t.Fatal("hasScopedCommand(pnpm) = true for a binary that was never written")
	}
}

// Nothing active means no scoped PATH at all, so every probe is absent rather
// than an unqualified lookup that could fall through to a host binary.
func TestHasScopedCommand_NoActiveVersion(t *testing.T) {
	s, _ := newInstallTestService(t, "")
	if s.hasScopedCommand("corepack", sdk.NodeJS) {
		t.Fatal("hasScopedCommand = true with no active nodejs version")
	}
}

// Node >= 25 dropped corepack from the distribution, so the version gate alone
// would send the install down a route that can only fail. But corepack can be
// installed back with `npm install -g corepack`, and then the route is the
// right one: the decision has to follow the binary, not the major version.
func TestInstallPnpm_CorepackAddedOnNewNode_UsesCorepack(t *testing.T) {
	s, binDir := newInstallTestService(t, "25.0.0")
	writeFakeTool(t, binDir, "corepack", corepackOKWin, corepackOKUnix)
	marker := markerFile(t)
	fakeNpmOK(t, binDir, marker)
	if err := s.InstallPackageManager("pnpm"); err != nil {
		t.Fatalf("InstallPackageManager(pnpm) = %v; want nil via corepack", err)
	}
	assertMarker(t, marker, false)
}

// A package manager whose binary resolves but whose version probe fails must
// still read as not installed -- the WARN this now emits explains why in the
// log without changing what the card shows.
func TestGetPackageManagers_ProbeFails_ReportsNotInstalled(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	writeFakeTool(t, binDir, "npm",
		"@echo off\r\necho 11.20.0\r\nexit /b 0\r\n",
		"#!/bin/sh\necho 11.20.0\nexit 0\n")
	writeFakeTool(t, binDir, "yarn", failToolWin, failToolUnix)
	cards := s.GetPackageManagers("nodejs")
	byName := map[string]sdk.PackageManagerInfo{}
	for _, pm := range cards {
		byName[pm.Name] = pm
	}
	if !byName["npm"].Installed || byName["npm"].Version != "11.20.0" {
		t.Fatalf("npm card = %+v; want installed 11.20.0", byName["npm"])
	}
	if byName["yarn"].Installed || byName["yarn"].Version != "" {
		t.Fatalf("yarn card = %+v; want not installed with an empty version", byName["yarn"])
	}
}

// The probes run concurrently, so each slot must keep its own card's result:
// a crossed index would still produce six correctly named cards and would go
// unnoticed while every fake reports the same version.
func TestGetPackageManagers_ConcurrentProbes_KeepCardOrder(t *testing.T) {
	s, binDir := newInstallTestService(t, "23.0.0")
	want := map[string]string{
		"npm": "1.0.0", "yarn": "2.0.0", "pnpm": "3.0.0",
		"cnpm": "4.0.0", "nrm": "5.0.0", "corepack": "6.0.0",
	}
	for name, ver := range want {
		writeFakeTool(t, binDir, name,
			"@echo off\r\necho "+ver+"\r\nexit /b 0\r\n",
			"#!/bin/sh\necho "+ver+"\nexit 0\n")
	}
	for _, pm := range s.GetPackageManagers("nodejs") {
		if !pm.Installed {
			t.Fatalf("%s card = %+v; want installed", pm.Name, pm)
		}
		if pm.Version != want[pm.Name] {
			t.Fatalf("%s card version = %q; want %q", pm.Name, pm.Version, want[pm.Name])
		}
	}
}

// The backend half of the uninstall contract: with no active version there is
// nothing to probe, so the answer is no cards at all -- not cards resolved out
// of a leftover directory, and not the previous version's. The GUI refetches
// after an uninstall (pinned by storage.TestUninstallRefetchesPackageManagers);
// this early return is what makes that refetch clear the panel.
func TestGetPackageManagers_NoActiveVersion_NoCards(t *testing.T) {
	for _, sdkType := range []string{"nodejs", "python", "php"} {
		s, _ := newInstallTestService(t, "")
		if got := s.GetPackageManagers(sdkType); len(got) != 0 {
			t.Errorf("GetPackageManagers(%s) = %+v; want no cards with no active version", sdkType, got)
		}
	}
}
