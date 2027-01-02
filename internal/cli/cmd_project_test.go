package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"svc/internal/project"
	"svc/internal/sdk"
)

// projectRepo builds home/repo/{.git,sub} and returns the repo root. It stays
// inside the fake HOME so the discovery walk can reach it.
func projectRepo(t *testing.T, home string) string {
	t.Helper()
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repo
}

// canon is the directory spelling the registry stores: symlinks resolved
// (macOS keeps t.TempDir() under /var, a link to /private/var).
func canon(t *testing.T, dir string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// readPinFile returns the raw content of a .svc.toml.
func readPinFile(t *testing.T, dir string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, project.FileName))
	if err != nil {
		t.Fatalf("read .svc.toml in %s: %v", dir, err)
	}
	return string(data)
}

// registeredProjects returns the project registry as the CLI reads it.
func registeredProjects(t *testing.T, home string) []string {
	t.Helper()
	dirs, err := project.NewRegistry(filepath.Join(home, ".svc")).List()
	if err != nil {
		t.Fatalf("read the project registry: %v", err)
	}
	return dirs
}

// runHomeIn is runHome with the project working directory pinned to dir. The
// CLI resolves .svc.toml discovery against ExecuteInput.Cwd rather than the
// process directory, so a test can stand inside a repository without changing
// the directory every guard in this package reads the repository from.
func runHomeIn(t *testing.T, home, dir string, args ...string) (int, *streams) {
	t.Helper()
	return runHomeInEnv(t, home, dir, &Environment{}, args...)
}

// runHomeInTTY is runHomeIn at an interactive terminal in English, which is
// what prints the notes a pipe suppresses.
func runHomeInTTY(t *testing.T, home, dir string, args ...string) (int, *streams) {
	t.Helper()
	return runHomeInEnv(t, home, dir, &Environment{StdinTTY: true, StdoutTTY: true, EnvNoColor: "1", EnvLang: "en"}, args...)
}

func runHomeInEnv(t *testing.T, home, dir string, env *Environment, args ...string) (int, *streams) {
	t.Helper()
	s := newStreams()
	code := Execute(ExecuteInput{
		Args:     args,
		Catalogs: shippedCatalogs(t),
		Stdin:    s.stdin,
		Stdout:   s.stdout,
		Stderr:   s.stderr,
		OpenHome: homeAt(t, home),
		Env:      env,
		Cwd:      dir,
	})
	return code, s
}

func TestUsePinsAnInstalledVersionInTheProject(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.22.0", "1.23.0")
	repo := projectRepo(t, home)
	pinDir := filepath.Join(repo, "sub")

	code, s := runHomeIn(t, home, pinDir, "--json", "use", goSdk, "1.23.0", "--yes")
	if code != ExitOK {
		t.Fatalf("svc use = exit %d, want 0; stderr:\n%s", code, s.stderr)
	}
	var result UseResult
	decodeJSON(t, s, &result)
	if result.Action != actionUsePin || result.SdkType != goSdk || result.Version != "1.23.0" {
		t.Errorf("result = %+v, want a pin of go 1.23.0", result)
	}
	if result.Project != canon(t, pinDir) || result.File != filepath.Join(canon(t, pinDir), project.FileName) {
		t.Errorf("result paths = (%q, %q), want the working directory %q", result.Project, result.File, canon(t, pinDir))
	}
	if got := readPinFile(t, pinDir); got != "go = \"1.23.0\"\n" {
		t.Errorf(".svc.toml = %q", got)
	}
	// The project is registered so the window lists it.
	if regs := registeredProjects(t, home); len(regs) != 1 || regs[0] != canon(t, pinDir) {
		t.Errorf("registry = %v, want [%s]", regs, canon(t, pinDir))
	}
	// use is a project pin: the global active version is untouched.
	if code, s := runHome(t, home, "--json", "current", goSdk); code != ExitOK || json.Valid(s.stdout.Bytes()) == false {
		t.Fatalf("svc current = exit %d; stderr:\n%s", code, s.stderr)
	}
}

func TestUsePinsTheRepositoryRootFromASubdirectory(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")
	repo := projectRepo(t, home)
	if err := os.WriteFile(filepath.Join(repo, project.FileName), []byte("go = \"1.22.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, s := runHomeIn(t, home, filepath.Join(repo, "sub"), "use", goSdk, "1.23.0", "--yes"); code != ExitOK {
		t.Fatalf("svc use = exit %d; stderr:\n%s", code, s.stderr)
	}
	if got := readPinFile(t, repo); got != "go = \"1.23.0\"\n" {
		t.Errorf("repo root .svc.toml = %q, want the existing pin replaced", got)
	}
	if _, err := os.Stat(filepath.Join(repo, "sub", project.FileName)); !os.IsNotExist(err) {
		t.Error("svc use wrote a second .svc.toml in the subdirectory instead of updating the repository root")
	}
}

func TestUseRefusesAnUninstalledVersionWithTheInstallHint(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")
	repo := projectRepo(t, home)
	// TTY mode is what prints notes: in a pipe the hint is suppressed by
	// design, so the note is asserted at a terminal.
	code, s := runHomeInTTY(t, home, repo, "use", goSdk, "1.99.0", "--yes")
	if code != ExitNotFound {
		t.Fatalf("svc use on a missing version = exit %d, want %d; stderr:\n%s", code, ExitNotFound, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), "svc install go 1.99.0") {
		t.Errorf("stderr = %q, want the install hint naming the exact command", s.stderr)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); !os.IsNotExist(err) {
		t.Error("a refused pin still created .svc.toml")
	}
}

func TestUseRefusesTheHomeDirectory(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")

	code, s := runHomeIn(t, home, home, "--lang", "en", "use", goSdk, "1.23.0", "--yes")
	if code != ExitUsage {
		t.Fatalf("svc use in $HOME = exit %d, want %d; stderr:\n%s", code, ExitUsage, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), "home directory is not a project") {
		t.Errorf("stderr = %q, want the translated home refusal", s.stderr)
	}
	if _, err := os.Stat(filepath.Join(home, project.FileName)); !os.IsNotExist(err) {
		t.Error("svc use created a .svc.toml in $HOME")
	}
}

func TestUseAsksForConfirmationOnAPipe(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")
	repo := projectRepo(t, home)

	code, s := runHomeIn(t, home, repo, "use", goSdk, "1.23.0")
	if code != ExitUsage {
		t.Fatalf("svc use without --yes on a pipe = exit %d, want %d; stderr:\n%s", code, ExitUsage, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); !os.IsNotExist(err) {
		t.Error("a declined confirmation still wrote the pin")
	}
}

func TestUseUnsetRemovesThePinAndKeepsTheFile(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")
	repo := projectRepo(t, home)
	file := filepath.Join(repo, project.FileName)
	if err := os.WriteFile(file, []byte("# keep\ngo = \"1.23.0\"\nnodejs = \"20.11.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, s := runHomeIn(t, home, repo, "--json", "use", goSdk, "--unset", "--yes")
	if code != ExitOK {
		t.Fatalf("svc use --unset = exit %d; stderr:\n%s", code, s.stderr)
	}
	var result UseResult
	decodeJSON(t, s, &result)
	if result.Action != actionUseUnset || result.Version != "1.23.0" || result.Warning != "" {
		t.Errorf("result = %+v", result)
	}
	if got := readPinFile(t, repo); got != "# keep\nnodejs = \"20.11.0\"\n" {
		t.Errorf("after unset, .svc.toml = %q", got)
	}
}

func TestUseUnsetWarnsWhenTheSdkIsNotPinned(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	repo := projectRepo(t, home)
	file := filepath.Join(repo, project.FileName)
	if err := os.WriteFile(file, []byte("nodejs = \"20.11.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, s := runHomeIn(t, home, repo, "--json", "use", goSdk, "--unset", "--yes")
	if code != ExitOK {
		t.Fatalf("svc use --unset of an unpinned SDK = exit %d, want 0; stderr:\n%s", code, s.stderr)
	}
	var result UseResult
	decodeJSON(t, s, &result)
	if result.Warning != warningNotPinned {
		t.Errorf("warning = %q, want %q", result.Warning, warningNotPinned)
	}
	if got := readPinFile(t, repo); got != "nodejs = \"20.11.0\"\n" {
		t.Errorf(".svc.toml was modified: %q", got)
	}
}

func TestUseUnsetWithoutAFileIsNotFound(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	repo := projectRepo(t, home)

	code, _ := runHomeIn(t, home, repo, "use", goSdk, "--unset", "--yes")
	if code != ExitNotFound {
		t.Fatalf("svc use --unset with no .svc.toml = exit %d, want %d", code, ExitNotFound)
	}
}

func TestUseProjectFlagTargetsAnotherDirectory(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.23.0")
	repo := projectRepo(t, home)
	other := filepath.Join(home, "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	// The working directory is not the target: --project decides.
	code, s := runHomeIn(t, home, home, "--json", "use", goSdk, "1.23.0", "--project", other, "--yes")
	if code != ExitOK {
		t.Fatalf("svc use --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	var result UseResult
	decodeJSON(t, s, &result)
	if result.Project != canon(t, other) {
		t.Errorf("project = %q, want %q", result.Project, canon(t, other))
	}
	if got := readPinFile(t, other); got != "go = \"1.23.0\"\n" {
		t.Errorf(".svc.toml = %q", got)
	}
	_ = repo
}

func TestUseGlobalIsSwitch(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	seedGoVersion(home, "1.22.0", "1.23.0")
	repo := projectRepo(t, home)

	code, s := runHomeIn(t, home, repo, "--json", "use", goSdk, "1.23.0", "--global", "--yes")
	if code != ExitOK {
		t.Fatalf("svc use --global = exit %d; stderr:\n%s", code, s.stderr)
	}
	var result MutationResult
	decodeJSON(t, s, &result)
	if result.Action != actionSwitch || result.Version != "1.23.0" {
		t.Errorf("result = %+v, want the switch result", result)
	}
	// The global switch never writes a project file.
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); !os.IsNotExist(err) {
		t.Error("svc use --global wrote a .svc.toml")
	}
	code, s = runHome(t, home, "current", goSdk)
	if code != ExitOK || strings.TrimSpace(s.stdout.String()) != "1.23.0" {
		t.Errorf("svc current after --global = %q (exit %d), want 1.23.0", s.stdout, code)
	}
}

func TestUseRejectsConflictingFlags(t *testing.T) {
	cases := [][]string{
		{"use", goSdk, "--unset", "1.23.0"},
		{"use", goSdk, "1.23.0", "--global", "--unset"},
		{"use", goSdk, "1.23.0", "--global", "--project", "/tmp"},
		{"use", goSdk},
		{"use", goSdk, "--global"},
		{"use"},
	}
	for _, args := range cases {
		code, s := runArgs(t, &Environment{EnvLang: "en"}, nil, args...)
		if code != ExitUsage {
			t.Errorf("svc %s = exit %d, want %d; stderr:\n%s", strings.Join(args, " "), code, ExitUsage, s.stderr)
		}
	}
}

func TestProjectAddRegistersOnlyAndRemoveKeepsTheFile(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	repo := projectRepo(t, home)

	code, s := runHome(t, home, "--json", "project", "add", repo, "--yes")
	if code != ExitOK {
		t.Fatalf("svc project add = exit %d; stderr:\n%s", code, s.stderr)
	}
	var change ProjectChangeResult
	decodeJSON(t, s, &change)
	if change.Action != "add" || change.Project != canon(t, repo) {
		t.Errorf("result = %+v", change)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); !os.IsNotExist(err) {
		t.Error("svc project add created a .svc.toml; registering must only register")
	}

	code, s = runHome(t, home, "--json", "project", "list")
	if code != ExitOK {
		t.Fatalf("svc project list = exit %d; stderr:\n%s", code, s.stderr)
	}
	var views []project.View
	decodeJSON(t, s, &views)
	if len(views) != 1 || views[0].Path != canon(t, repo) || views[0].HasFile {
		t.Fatalf("project list = %+v", views)
	}

	// A pin written later is visible through the same registry, and removing
	// the project leaves the file in the repository alone.
	if err := os.WriteFile(filepath.Join(repo, project.FileName), []byte("go = \"1.23.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, s = runHome(t, home, "--json", "project", "list")
	if code != ExitOK {
		t.Fatalf("svc project list = exit %d; stderr:\n%s", code, s.stderr)
	}
	decodeJSON(t, s, &views)
	if len(views) != 1 || views[0].Pins["go"] != "1.23.0" {
		t.Fatalf("project list after pin = %+v", views)
	}
	if code, s := runHome(t, home, "project", "remove", repo, "--yes"); code != ExitOK {
		t.Fatalf("svc project remove = exit %d; stderr:\n%s", code, s.stderr)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); err != nil {
		t.Errorf("svc project remove deleted the repository's .svc.toml: %v", err)
	}
	if regs := registeredProjects(t, home); len(regs) != 0 {
		t.Errorf("registry after remove = %v, want empty", regs)
	}
	// Removing it again is a not-found, not a silent success.
	if code, _ := runHome(t, home, "project", "remove", repo, "--yes"); code != ExitNotFound {
		t.Errorf("second remove = exit %d, want %d", code, ExitNotFound)
	}
}

func TestProjectAddRefusesHomeAndMissingDirectories(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	if code, _ := runHome(t, home, "project", "add", home, "--yes"); code != ExitUsage {
		t.Errorf("project add $HOME = exit %d, want %d", code, ExitUsage)
	}
	if code, _ := runHome(t, home, "project", "add", filepath.Join(home, "nope"), "--yes"); code != ExitNotFound {
		t.Errorf("project add of a missing directory = exit %d, want %d", code, ExitNotFound)
	}
}

// projectFixture is the shared setup for the --project read commands: Go 1.22
// is globally active, Go 1.23 is installed but not active, and the repository
// pins 1.23.
func projectFixture(t *testing.T) (home, repo string) {
	t.Helper()
	home = t.TempDir()
	seedGoVersion(home, "1.22.0", "1.23.0")
	repo = projectRepo(t, home)
	if code, s := runHome(t, home, "switch", goSdk, "1.22.0", "--yes"); code != ExitOK {
		t.Fatalf("seeding the global active version = exit %d; stderr:\n%s", code, s.stderr)
	}
	if err := os.WriteFile(filepath.Join(repo, project.FileName), []byte("go = \"1.23.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return home, repo
}

// projectCwd is the directory the --project read tests stand in: a
// subdirectory of the repository, so the walk up to the root is exercised too.
func projectCwd(repo string) string { return filepath.Join(repo, "sub") }

func TestListProjectViewShowsTheEffectiveVersion(t *testing.T) {
	home, repo := projectFixture(t)

	code, s := runHomeIn(t, home, projectCwd(repo), "--json", "list", "--project")
	if code != ExitOK {
		t.Fatalf("svc list --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	var view project.View
	decodeJSON(t, s, &view)
	if view.Path != canon(t, repo) || !view.HasFile || view.Pins["go"] != "1.23.0" {
		t.Fatalf("view = %+v", view)
	}
	var goRes project.Resolution
	for _, res := range view.SDKs {
		if res.SDK == goSdk {
			goRes = res
		}
	}
	if goRes.EffectiveVersion != "1.23.0" || goRes.GlobalVersion != "1.22.0" || goRes.Source != project.SourceProject || !goRes.Installed || goRes.Missing {
		t.Errorf("go resolution = %+v", goRes)
	}

	// Text mode: the project header, the pin and the effective column.
	code, s = runHomeIn(t, home, projectCwd(repo), "list", "--project")
	if code != ExitOK {
		t.Fatalf("svc list --project (text) = exit %d; stderr:\n%s", code, s.stderr)
	}
	out := s.stdout.String()
	if !strings.Contains(out, canon(t, repo)) || !strings.Contains(out, "1.23.0") || !strings.Contains(out, "1.22.0") {
		t.Errorf("text output = %q, want the project path, the pin and the global version", out)
	}
}

func TestCurrentProjectPrintsTheEffectiveVersion(t *testing.T) {
	home, repo := projectFixture(t)

	code, s := runHomeIn(t, home, projectCwd(repo), "current", goSdk, "--project")
	if code != ExitOK || strings.TrimSpace(s.stdout.String()) != "1.23.0" {
		t.Fatalf("svc current go --project = %q (exit %d), want 1.23.0; stderr:\n%s", s.stdout, code, s.stderr)
	}
	// Without the flag the answer stays global, so existing scripts keep working.
	code, s = runHomeIn(t, home, projectCwd(repo), "current", goSdk)
	if code != ExitOK || strings.TrimSpace(s.stdout.String()) != "1.22.0" {
		t.Fatalf("svc current go = %q (exit %d), want the global 1.22.0", s.stdout, code)
	}
}

func TestStatusProjectReportsTheResolution(t *testing.T) {
	home, repo := projectFixture(t)
	code, s := runHomeIn(t, home, projectCwd(repo), "--json", "status", goSdk, "--project")
	if code != ExitOK {
		t.Fatalf("svc status --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	var res project.Resolution
	decodeJSON(t, s, &res)
	if res.SDK != goSdk || res.EffectiveVersion != "1.23.0" || res.Source != project.SourceProject {
		t.Errorf("resolution = %+v", res)
	}
	code, s = runHomeIn(t, home, projectCwd(repo), "status", goSdk, "--project")
	if code != ExitOK || !strings.Contains(s.stdout.String(), "1.23.0") {
		t.Errorf("text status --project = %q (exit %d)", s.stdout, code)
	}
}

func TestDirProjectReturnsTheEffectiveVersionDirectory(t *testing.T) {
	home, repo := projectFixture(t)
	code, s := runHomeIn(t, home, projectCwd(repo), "dir", goSdk, "--project")
	if code != ExitOK {
		t.Fatalf("svc dir --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	want := filepath.Join(home, ".svc", goSdk, "1.23.0")
	if got := strings.TrimSpace(s.stdout.String()); got != want {
		t.Errorf("svc dir go --project = %q, want %q", got, want)
	}
	// Without the flag dir keeps answering the SDK's install root.
	code, s = runHomeIn(t, home, projectCwd(repo), "dir", goSdk)
	if code != ExitOK || strings.TrimSpace(s.stdout.String()) != filepath.Join(home, ".svc", goSdk) {
		t.Errorf("svc dir go = %q (exit %d), want the SDK root", s.stdout, code)
	}
}

func TestProjectWithAMissingPinIsReportedAsMissing(t *testing.T) {
	home := t.TempDir()
	seedGoVersion(home, "1.22.0")
	repo := projectRepo(t, home)
	if err := os.WriteFile(filepath.Join(repo, project.FileName), []byte("go = \"1.99.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	code, s := runHomeIn(t, home, repo, "--json", "current", goSdk, "--project")
	if code != ExitOK {
		t.Fatalf("svc current --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	var res project.Resolution
	decodeJSON(t, s, &res)
	if !res.Missing || res.Installed || res.EffectiveVersion != "1.99.0" {
		t.Errorf("resolution = %+v, want a missing pin that never falls back", res)
	}
	// Text mode paints the fix on stdout when --project prints the status.
	code, s = runHomeIn(t, home, projectCwd(repo), "status", goSdk, "--project")
	if code != ExitOK || !strings.Contains(s.stdout.String(), "svc install go 1.99.0") {
		t.Errorf("status --project text = %q (exit %d), want the install hint", s.stdout, code)
	}
}

func TestVersionsProjectMarksThePinnedVersion(t *testing.T) {
	home, repo := projectFixture(t)
	// Seed a cached list so the command needs no network.
	seedVersions(sdk.Golang, versions(version("1.22.0", false, ""), version("1.23.0", false, "")))

	code, s := runHomeIn(t, home, projectCwd(repo), "versions", goSdk, "--offline", "--project")
	if code != ExitOK {
		t.Fatalf("svc versions --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	pinned := catalogWord(t, "zh", "project.pinTag", nil)
	row := tableRow(outLines(s), "1.23.0")
	if !strings.Contains(row, pinned) {
		t.Errorf("row for the pinned version = %q, want the %q tag\noutput:\n%s", row, pinned, s.stdout)
	}
	// Without --project the pin plays no part.
	code, s = runHomeIn(t, home, projectCwd(repo), "versions", goSdk, "--offline")
	if code != ExitOK {
		t.Fatalf("svc versions = exit %d; stderr:\n%s", code, s.stderr)
	}
	if strings.Contains(s.stdout.String(), pinned) {
		t.Errorf("svc versions without --project mentions the project pin:\n%s", s.stdout)
	}
}

func TestProjectContextNoteAppearsAtATTYOnly(t *testing.T) {
	home, repo := projectFixture(t)

	// At a TTY a global read prints the governing project on stderr.
	code, s := runHomeInTTY(t, home, projectCwd(repo), "current", goSdk)
	if code != ExitOK {
		t.Fatalf("svc current = exit %d; stderr:\n%s", code, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), filepath.Join(repo, project.FileName)) {
		t.Errorf("stderr = %q, want the governing file note", s.stderr)
	}
	if strings.TrimSpace(s.stdout.String()) != "1.22.0" {
		t.Errorf("stdout = %q, want the global answer untouched by the note", s.stdout)
	}

	// With --project the note is not needed: the answer IS the project's.
	code, s = runHomeInTTY(t, home, projectCwd(repo), "current", goSdk, "--project")
	if code != ExitOK {
		t.Fatalf("svc current --project = exit %d; stderr:\n%s", code, s.stderr)
	}
	if strings.Contains(s.stderr.String(), "governed by") {
		t.Errorf("--project still printed the governing note: %q", s.stderr)
	}
}

// TestProjectPruneUnregistersOnlyMissingDirectories pins `svc project prune`:
// it drops the registrations whose directory is gone, keeps a project whose
// directory exists even when its .svc.toml is malformed, asks before removing
// anything (a pipe without --yes declines), reports the removed paths through
// --json, and is a no-op with an empty array when there is nothing to prune.
func TestProjectPruneUnregistersOnlyMissingDirectories(t *testing.T) {
	skipOnWindowsRegistryWrites(t)
	home := t.TempDir()
	keep := projectRepo(t, home)
	broken := filepath.Join(home, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(broken, project.FileName), []byte("oops\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(home, "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{keep, broken, gone} {
		if code, s := runHome(t, home, "project", "add", d, "--yes"); code != ExitOK {
			t.Fatalf("project add %s = exit %d; stderr:\n%s", d, code, s.stderr)
		}
	}
	// The registry stores canonical paths; read them back before the directory
	// is deleted (EvalSymlinks cannot resolve a path that no longer exists).
	before := registeredProjects(t, home)
	if len(before) != 3 {
		t.Fatalf("registry after three adds = %v, want three entries", before)
	}
	keepStored, brokenStored, goneStored := before[0], before[1], before[2]
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	code, s := runHome(t, home, "--json", "project", "list")
	if code != ExitOK {
		t.Fatalf("project list = exit %d; stderr:\n%s", code, s.stderr)
	}
	var views []project.View
	decodeJSON(t, s, &views)
	if len(views) != 3 {
		t.Fatalf("project list = %d views, want three", len(views))
	}
	missing := map[string]bool{}
	for _, v := range views {
		missing[v.Path] = v.Missing
	}
	if !missing[goneStored] || missing[keepStored] || missing[brokenStored] {
		t.Fatalf("Missing flags = %v, want only the vanished directory marked", missing)
	}

	// A pipe without --yes declines the confirmation: nothing is removed.
	if code, _ := runHome(t, home, "project", "prune"); code != ExitUsage {
		t.Fatalf("project prune without --yes = exit %d, want %d", code, ExitUsage)
	}
	if regs := registeredProjects(t, home); len(regs) != 3 {
		t.Fatalf("a declined prune changed the registry: %v", regs)
	}

	code, s = runHome(t, home, "--json", "project", "prune", "--yes")
	if code != ExitOK {
		t.Fatalf("project prune --yes = exit %d; stderr:\n%s", code, s.stderr)
	}
	var result ProjectPruneResult
	decodeJSON(t, s, &result)
	if result.Action != "prune" || len(result.Removed) != 1 || result.Removed[0] != goneStored {
		t.Errorf("prune result = %+v, want only %s removed", result, goneStored)
	}
	regs := registeredProjects(t, home)
	if len(regs) != 2 || regs[0] != keepStored || regs[1] != brokenStored {
		t.Errorf("registry after prune = %v, want [%s %s]", regs, keepStored, brokenStored)
	}
	if _, err := os.Stat(filepath.Join(broken, project.FileName)); err != nil {
		t.Errorf("prune touched the malformed project's .svc.toml: %v", err)
	}

	// Nothing left to prune: exit 0, an empty array, no prompt needed.
	code, s = runHome(t, home, "--json", "project", "prune", "--yes")
	if code != ExitOK {
		t.Fatalf("second project prune = exit %d; stderr:\n%s", code, s.stderr)
	}
	var again ProjectPruneResult
	decodeJSON(t, s, &again)
	if again.Action != "prune" || again.Removed == nil || len(again.Removed) != 0 {
		t.Errorf("second prune result = %+v, want action=prune removed=[]", again)
	}
}
