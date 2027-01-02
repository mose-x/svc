package project

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"svc/internal/apperr"
	"svc/internal/config"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// --- Parse -----------------------------------------------------------------

func TestParseAcceptsTheDocumentedSubset(t *testing.T) {
	pins, err := Parse([]byte("# toolchain\n\nnodejs = \"20.11.0\"\ngo = \"1.25.5\" # a comment\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(pins) != 2 || pins["nodejs"] != "20.11.0" || pins["go"] != "1.25.5" {
		t.Fatalf("Parse = %v, want nodejs=20.11.0 go=1.25.5", pins)
	}
}

func TestParseEmptyFilePinsNothing(t *testing.T) {
	for _, content := range []string{"", "\n\n", "# only a comment\n", "   \n"} {
		pins, err := Parse([]byte(content))
		if err != nil {
			t.Fatalf("Parse(%q): %v", content, err)
		}
		if len(pins) != 0 {
			t.Fatalf("Parse(%q) = %v, want no pins", content, pins)
		}
	}
}

func TestParseToleratesBOMAndCRLF(t *testing.T) {
	pins, err := Parse([]byte("\ufeffnodejs = \"20.11.0\"\r\ngo = \"1.25.5\"\r\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if pins["nodejs"] != "20.11.0" || pins["go"] != "1.25.5" {
		t.Fatalf("Parse = %v", pins)
	}
}

func TestParseRejectsBadInput(t *testing.T) {
	cases := map[string]string{
		"unknown sdk":        `node = "20.11.0"`,
		"unquoted value":     `nodejs = 20.11.0`,
		"single quotes":      `nodejs = '20.11.0'`,
		"missing equals":     `nodejs "20.11.0"`,
		"duplicate key":      "nodejs = \"20.11.0\"\nnodejs = \"22.0.0\"",
		"unterminated":       `nodejs = "20.11.0`,
		"trailing garbage":   `nodejs = "20.11.0" more`,
		"empty version":      `nodejs = ""`,
		"version with space": `nodejs = "20 11"`,
		"path traversal":     `nodejs = ".."`,
		"path separator":     `nodejs = "20/11"`,
		"bad key":            `Node.js = "20.11.0"`,
	}
	for name, content := range cases {
		if _, err := Parse([]byte(content)); err == nil {
			t.Errorf("%s: Parse(%q) succeeded, want an error", name, content)
		}
	}
}

func TestParseRejectsOversizedFiles(t *testing.T) {
	big := strings.Repeat("# padding\n", maxFileSize/10+10)
	if _, err := Parse([]byte(big)); err == nil {
		t.Fatal("Parse accepted a file larger than maxFileSize")
	}
}

func TestParseErrorsCarryTheLineNumber(t *testing.T) {
	_, err := Parse([]byte("nodejs = \"20.11.0\"\nnode = \"1.0.0\"\n"))
	if err == nil {
		t.Fatal("want an error")
	}
	if !strings.Contains(err.Error(), "line 2") {
		t.Errorf("error %q does not name the offending line", err)
	}
}

// --- Discover / Lookup -------------------------------------------------------

// projectTree builds home/repo/{.git,.svc.toml}/sub/deep and returns the dirs.
func projectTree(t *testing.T) (home, repo, deep string) {
	t.Helper()
	home = t.TempDir()
	repo = filepath.Join(home, "repo")
	deep = filepath.Join(repo, "sub", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\n")
	return home, repo, deep
}

func TestDiscoverFindsTheNearestFileWalkingUp(t *testing.T) {
	home, repo, deep := projectTree(t)
	if got := Discover(deep, home); got != filepath.Join(repo, FileName) {
		t.Fatalf("Discover(deep) = %q, want the repo's %s", got, FileName)
	}
	// A closer file wins over the repository root's.
	closer := filepath.Join(repo, "sub", FileName)
	writeFile(t, closer, "go = \"1.25.5\"\n")
	if got := Discover(deep, home); got != closer {
		t.Fatalf("Discover(deep) = %q, want the nearer %q", got, closer)
	}
}

func TestDiscoverStopsAtTheGitRoot(t *testing.T) {
	home := t.TempDir()
	outer := filepath.Join(home, "outer")
	repo := filepath.Join(outer, "repo")
	writeFile(t, filepath.Join(outer, FileName), "nodejs = \"20.11.0\"\n")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Discover(repo, home); got != "" {
		t.Fatalf("Discover crossed the git root: %q", got)
	}
}

func TestDiscoverIgnoresTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	writeFile(t, filepath.Join(home, FileName), "nodejs = \"20.11.0\"\n")
	plain := filepath.Join(home, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Discover(plain, home); got != "" {
		t.Fatalf("Discover(plain) = %q; $HOME/.svc.toml must govern nothing", got)
	}
	if got := Discover(home, home); got != "" {
		t.Fatalf("Discover(home) = %q, want none", got)
	}
}

func TestLookupReturnsThePinAndTheFileThatPinsIt(t *testing.T) {
	home, repo, deep := projectTree(t)
	version, file, err := Lookup(deep, home, "nodejs")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	if version != "20.11.0" || file != filepath.Join(repo, FileName) {
		t.Fatalf("Lookup = (%q, %q), want (20.11.0, repo file)", version, file)
	}
	// An SDK the file does not mention is not pinned.
	version, _, err = Lookup(deep, home, "go")
	if err != nil || version != "" {
		t.Fatalf("Lookup(go) = (%q, %v), want (\"\", nil)", version, err)
	}
	// No governing file at all.
	if version, file, err := Lookup(home, home, "nodejs"); err != nil || version != "" || file != "" {
		t.Fatalf("Lookup(home) = (%q, %q, %v), want empty", version, file, err)
	}
}

func TestLookupRefusesAMalformedFile(t *testing.T) {
	home, repo, deep := projectTree(t)
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\nnonsense\n")
	_, file, err := Lookup(deep, home, "nodejs")
	if err == nil {
		t.Fatal("Lookup accepted a malformed .svc.toml")
	}
	if !strings.Contains(err.Error(), file) {
		t.Errorf("error %q does not name the file %q", err, file)
	}
}

// --- SetPin / UnsetPin -------------------------------------------------------

func TestSetPinCreatesTheFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := SetPin(path, "nodejs", "20.11.0"); err != nil {
		t.Fatalf("SetPin: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "nodejs = \"20.11.0\"\n" {
		t.Fatalf("file = %q", data)
	}
}

func TestSetPinKeepsHandEditsAndComments(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	writeFile(t, path, "# pinned by hand\ngo = \"1.25.5\"\nnodejs = \"20.11.0\" # old\n")
	if err := SetPin(path, "nodejs", "22.0.0"); err != nil {
		t.Fatalf("SetPin: %v", err)
	}
	data, _ := os.ReadFile(path)
	want := "# pinned by hand\ngo = \"1.25.5\"\nnodejs = \"22.0.0\"\n"
	if string(data) != want {
		t.Fatalf("file = %q, want %q", data, want)
	}
	// A new key is appended rather than rewriting the file.
	if err := SetPin(path, "python", "3.12.0"); err != nil {
		t.Fatalf("SetPin(python): %v", err)
	}
	data, _ = os.ReadFile(path)
	if !strings.HasSuffix(string(data), "python = \"3.12.0\"\n") || !strings.Contains(string(data), "# pinned by hand") {
		t.Fatalf("appending lost existing content: %q", data)
	}
}

func TestSetPinRefusesToOverwriteAMalformedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	writeFile(t, path, "this is not a pin file\n")
	err := SetPin(path, "nodejs", "20.11.0")
	if err == nil {
		t.Fatal("SetPin overwrote a malformed file")
	}
	data, _ := os.ReadFile(path)
	if string(data) != "this is not a pin file\n" {
		t.Fatalf("malformed file was modified: %q", data)
	}
}

func TestSetPinRejectsUnknownSandAndBadVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	if err := SetPin(path, "node", "20.11.0"); err == nil {
		t.Error("SetPin accepted an unknown SDK")
	}
	if err := SetPin(path, "nodejs", "../20"); err == nil {
		t.Error("SetPin accepted a version with a path separator")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("a rejected pin created the file")
	}
}

func TestSetPinLeavesNoTemporaryFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, FileName)
	if err := SetPin(path, "nodejs", "20.11.0"); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != FileName {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("directory holds %v, want only %s", names, FileName)
	}
}

func TestUnsetPinRemovesOnlyThatLine(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	writeFile(t, path, "# keep me\nnodejs = \"20.11.0\"\ngo = \"1.25.5\"\n")
	changed, err := UnsetPin(path, "nodejs")
	if err != nil || !changed {
		t.Fatalf("UnsetPin = (%v, %v), want (true, nil)", changed, err)
	}
	data, _ := os.ReadFile(path)
	if string(data) != "# keep me\ngo = \"1.25.5\"\n" {
		t.Fatalf("file = %q", data)
	}
	// Unsetting again is a no-op, and an absent file is a no-op too.
	if changed, err := UnsetPin(path, "nodejs"); err != nil || changed {
		t.Fatalf("second UnsetPin = (%v, %v), want (false, nil)", changed, err)
	}
	if changed, err := UnsetPin(filepath.Join(t.TempDir(), FileName), "nodejs"); err != nil || changed {
		t.Fatalf("UnsetPin(missing) = (%v, %v), want (false, nil)", changed, err)
	}
}

func TestUnsetPinRemovingTheLastPinLeavesAValidEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	writeFile(t, path, "nodejs = \"20.11.0\"\n")
	if _, err := UnsetPin(path, "nodejs"); err != nil {
		t.Fatal(err)
	}
	pins, err := Read(path)
	if err != nil {
		t.Fatalf("the emptied file no longer parses: %v", err)
	}
	if len(pins) != 0 {
		t.Fatalf("pins = %v, want none", pins)
	}
}

// --- Registry ---------------------------------------------------------------

func TestRegistryAddListRemove(t *testing.T) {
	svc := t.TempDir()
	reg := NewRegistry(svc)
	if list, err := reg.List(); err != nil || len(list) != 0 {
		t.Fatalf("List on a fresh home = (%v, %v), want empty", list, err)
	}
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	if err := reg.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := reg.Add(a); err != nil {
		t.Fatalf("re-adding is not a no-op: %v", err)
	}
	if err := reg.Add(b); err != nil {
		t.Fatal(err)
	}
	list, err := reg.List()
	if err != nil || len(list) != 2 || list[0] != filepath.Clean(a) || list[1] != filepath.Clean(b) {
		t.Fatalf("List = (%v, %v)", list, err)
	}
	if err := reg.Remove(a); err != nil {
		t.Fatal(err)
	}
	list, _ = reg.List()
	if len(list) != 1 || list[0] != filepath.Clean(b) {
		t.Fatalf("after Remove: %v", list)
	}
}

func TestRegistryRemoveRefusesAnUnregisteredPath(t *testing.T) {
	reg := NewRegistry(t.TempDir())
	err := reg.Remove(filepath.Join(t.TempDir(), "nope"))
	if err == nil {
		t.Fatal("Remove succeeded for an unregistered directory")
	}
	if !strings.Contains(err.Error(), "[svc:"+string(apperr.ProjectNotRegistered)+"]") {
		t.Fatalf("error = %v, want the project-not-registered marker", err)
	}
}

func TestRegistrySurvivesACorruptFileAsAnError(t *testing.T) {
	svc := t.TempDir()
	writeFile(t, filepath.Join(svc, RegistryFile), "{not json")
	if _, err := NewRegistry(svc).List(); err == nil {
		t.Fatal("List accepted a corrupt registry")
	}
}

// --- Service -----------------------------------------------------------------

// newTestService builds a Service over a fake home whose SVC dir is
// <home>/.svc, the layout both shells use.
func newTestService(t *testing.T) (*Service, string) {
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
	return NewService(cfg), home
}

// install seeds an installed version directory and, when active is true, makes
// it the globally active one.
func install(t *testing.T, svc *Service, sdkID, version string, active bool) {
	t.Helper()
	dir := filepath.Join(svc.cfg.SdkDir(sdkID), version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if active {
		if err := svc.cfg.SetActiveVersion(sdkID, version); err != nil {
			t.Fatal(err)
		}
	}
}

func TestResolveMatrix(t *testing.T) {
	svc, _ := newTestService(t)
	install(t, svc, "nodejs", "20.11.0", false)
	install(t, svc, "nodejs", "22.0.0", true)

	// Global only.
	res := svc.Resolve("nodejs", nil)
	if res.EffectiveVersion != "22.0.0" || res.Source != SourceGlobal || !res.Installed || res.Missing {
		t.Errorf("global-only = %+v", res)
	}
	// A pin overrides the global version.
	res = svc.Resolve("nodejs", map[string]string{"nodejs": "20.11.0"})
	if res.EffectiveVersion != "20.11.0" || res.Source != SourceProject || res.ProjectVersion != "20.11.0" ||
		res.GlobalVersion != "22.0.0" || !res.Installed || res.Missing {
		t.Errorf("pinned = %+v", res)
	}
	// A pin that is not installed is Missing and not Installed -- and never
	// falls back to the global version.
	res = svc.Resolve("nodejs", map[string]string{"nodejs": "18.0.0"})
	if res.EffectiveVersion != "18.0.0" || res.Source != SourceProject || res.Installed || !res.Missing {
		t.Errorf("missing pin = %+v", res)
	}
	// Neither pin nor global.
	res = svc.Resolve("go", nil)
	if res.EffectiveVersion != "" || res.Source != SourceNone || res.Installed || res.Missing {
		t.Errorf("unconfigured = %+v", res)
	}
}

func TestViewReadsPinsAndResolvesEverySdk(t *testing.T) {
	svc, home := newTestService(t)
	install(t, svc, "nodejs", "20.11.0", false)
	install(t, svc, "nodejs", "22.0.0", true)
	repo := filepath.Join(home, "repo")
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\n")

	view := svc.View(repo)
	if view.Error != "" || !view.HasFile || view.File != filepath.Join(canon(t, repo), FileName) {
		t.Fatalf("view = %+v", view)
	}
	if view.Pins["nodejs"] != "20.11.0" {
		t.Fatalf("pins = %v", view.Pins)
	}
	if len(view.SDKs) != len(svc.ResolveAll(nil)) {
		t.Fatalf("view resolves %d SDKs, want every registry SDK", len(view.SDKs))
	}
	if got := findResolution(t, view, "nodejs"); got.EffectiveVersion != "20.11.0" || got.Source != SourceProject {
		t.Errorf("nodejs = %+v", got)
	}
}

func TestViewReportsAMalformedFileWithoutFailing(t *testing.T) {
	svc, home := newTestService(t)
	repo := filepath.Join(home, "broken")
	writeFile(t, filepath.Join(repo, FileName), "oops\n")
	view := svc.View(repo)
	if view.Error == "" {
		t.Fatal("View hid the malformed file")
	}
	if len(view.Pins) != 0 {
		t.Fatalf("pins = %v, want none from a broken file", view.Pins)
	}
	if len(view.SDKs) == 0 {
		t.Fatal("a broken project should still resolve the SDKs against the global config")
	}
}

func TestViewForCWDWalksUpToTheProject(t *testing.T) {
	svc, home := newTestService(t)
	repo := filepath.Join(home, "repo")
	deep := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	// No file anywhere yet: the view is the working directory, with no pins.
	view := svc.ViewForCWD(deep)
	if view.Path != canon(t, deep) || view.HasFile {
		t.Fatalf("unpinned view = %+v", view)
	}
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\n")
	view = svc.ViewForCWD(deep)
	if view.Path != canon(t, repo) || !view.HasFile {
		t.Fatalf("pinned view = %+v, want the repo root", view)
	}
}

func TestProjectDirForCreatesInCWDOrFindsTheRoot(t *testing.T) {
	svc, home := newTestService(t)
	repo := filepath.Join(home, "repo")
	deep := filepath.Join(repo, "sub")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	// No .svc.toml yet: the pin lands in the directory the user stands in.
	if got, err := svc.ProjectDirFor(deep); err != nil || got != deep {
		t.Fatalf("ProjectDirFor(deep) = (%q, %v), want cwd", got, err)
	}
	// Once the repository root has one, a subdirectory writes to it.
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\n")
	if got, err := svc.ProjectDirFor(deep); err != nil || got != repo {
		t.Fatalf("ProjectDirFor(deep) = (%q, %v), want the repo root", got, err)
	}
	// $HOME is never a project.
	if _, err := svc.ProjectDirFor(home); err == nil || !strings.Contains(err.Error(), "[svc:project-home-refused]") {
		t.Fatalf("ProjectDirFor(home) = %v, want project-home-refused", err)
	}
}

func TestSetPinCreatesFileAndRegistersTheProject(t *testing.T) {
	svc, home := newTestService(t)
	install(t, svc, "nodejs", "20.11.0", true)
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := svc.SetPin(repo, "nodejs", "20.11.0")
	if err != nil {
		t.Fatalf("SetPin: %v", err)
	}
	if file != filepath.Join(canon(t, repo), FileName) {
		t.Fatalf("file = %q", file)
	}
	pins, err := Read(file)
	if err != nil || pins["nodejs"] != "20.11.0" {
		t.Fatalf("pins = (%v, %v)", pins, err)
	}
	views, err := svc.Projects()
	if err != nil || len(views) != 1 || views[0].Path != canon(t, repo) {
		t.Fatalf("Projects = (%+v, %v), want the pinned repo", views, err)
	}
	// Unsetting removes the pin but keeps the registration.
	_, changed, err := svc.UnsetPin(repo, "nodejs")
	if err != nil || !changed {
		t.Fatalf("UnsetPin = (%v, %v)", changed, err)
	}
	if views, _ := svc.Projects(); len(views) != 1 {
		t.Fatalf("unsetting unregistered the project: %+v", views)
	}
}

func TestRegisterDoesNotCreateAFile(t *testing.T) {
	svc, home := newTestService(t)
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := svc.Register(repo); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, FileName)); !os.IsNotExist(err) {
		t.Fatal("Register created a .svc.toml; registering must only register")
	}
	views, err := svc.Projects()
	if err != nil || len(views) != 1 || views[0].HasFile {
		t.Fatalf("Projects = (%+v, %v)", views, err)
	}
	if err := svc.Unregister(repo); err != nil {
		t.Fatalf("Unregister: %v", err)
	}
	if views, _ := svc.Projects(); len(views) != 0 {
		t.Fatalf("after Unregister: %+v", views)
	}
}

func TestRegisterRefusesHomeAndMissingDirs(t *testing.T) {
	svc, home := newTestService(t)
	if err := svc.Register(home); err == nil {
		t.Error("Register accepted $HOME")
	}
	if err := svc.Register(filepath.Join(home, "missing")); err == nil {
		t.Error("Register accepted a directory that does not exist")
	} else if !strings.Contains(err.Error(), "[svc:path-not-exist]") {
		t.Errorf("error = %v, want path-not-exist", err)
	}
}

func TestSetPinRequiresAnExistingDir(t *testing.T) {
	svc, home := newTestService(t)
	if _, err := svc.SetPin(filepath.Join(home, "missing"), "nodejs", "20.11.0"); err == nil {
		t.Fatal("SetPin accepted a missing project directory")
	}
}

func TestUnregisterKeepsTheFileOnDisk(t *testing.T) {
	svc, home := newTestService(t)
	repo := filepath.Join(home, "repo")
	writeFile(t, filepath.Join(repo, FileName), "nodejs = \"20.11.0\"\n")
	if err := svc.Register(repo); err != nil {
		t.Fatal(err)
	}
	if err := svc.Unregister(repo); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, FileName)); err != nil {
		t.Fatalf("Unregister touched the repository file: %v", err)
	}
}

func TestFormatPinsIsSorted(t *testing.T) {
	got := FormatPins(map[string]string{"nodejs": "20.11.0", "go": "1.25.5"})
	if got != "go=1.25.5, nodejs=20.11.0" {
		t.Fatalf("FormatPins = %q", got)
	}
	if FormatPins(nil) != "" {
		t.Fatal("FormatPins(nil) should be empty")
	}
}

// TestFilesystemErrorsAreNotMistakenForMissingOnes keeps the error paths
// honest: a path that exists but cannot be read is an error, not "no pins".
func TestUnreadableFileIsAnError(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no deny-read mode: os.Chmod only toggles the read-only attribute, which does not stop a read")
	}
	if os.Getuid() == 0 {
		t.Skip("root can read a 0000 file")
	}
	path := filepath.Join(t.TempDir(), FileName)
	writeFile(t, path, "nodejs = \"20.11.0\"\n")
	if err := os.Chmod(path, 0o000); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(path, 0o644)
	if _, err := Read(path); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Read(0000) = %v, want a permission error", err)
	}
}

// canon is what the service stores: the directory with symlinks resolved (on
// macOS a t.TempDir() lives under /var, a link to /private/var).
func canon(t *testing.T, dir string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

func findResolution(t *testing.T, view View, sdkID string) Resolution {
	t.Helper()
	for _, res := range view.SDKs {
		if res.SDK == sdkID {
			return res
		}
	}
	t.Fatalf("view has no resolution for %q", sdkID)
	return Resolution{}
}

// TestViewMarksAMissingDirectory splits the two reasons a View carries an
// Error: the registered directory is gone (Missing, prunable) versus a
// .svc.toml that cannot be parsed in a directory that still exists (not
// Missing -- the project is kept so the file can be repaired).
func TestViewMarksAMissingDirectory(t *testing.T) {
	svc, home := newTestService(t)

	gone := svc.View(filepath.Join(home, "gone"))
	if !gone.Missing || gone.Error == "" {
		t.Fatalf("vanished dir view = %+v, want Missing with an Error", gone)
	}

	broken := filepath.Join(home, "broken")
	writeFile(t, filepath.Join(broken, FileName), "oops\n")
	bv := svc.View(broken)
	if bv.Missing {
		t.Errorf("malformed .svc.toml view = %+v, want Missing=false", bv)
	}
	if bv.Error == "" {
		t.Error("malformed .svc.toml view lost its Error")
	}
}

// TestPruneMissingUnregistersOnlyVanishedDirectories pins what svc project
// prune / the window's clean-up button removes: every registered directory
// that no longer exists, nothing else. A registered project whose directory is
// intact but whose .svc.toml is malformed stays registered.
func TestPruneMissingUnregistersOnlyVanishedDirectories(t *testing.T) {
	svc, home := newTestService(t)
	keep := filepath.Join(home, "keep")
	broken := filepath.Join(home, "broken")
	gone := filepath.Join(home, "gone")
	for _, d := range []string{keep, broken, gone} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{keep, broken, gone} {
		if err := svc.Register(d); err != nil {
			t.Fatalf("Register(%s): %v", d, err)
		}
	}
	writeFile(t, filepath.Join(broken, FileName), "oops\n")
	// The registry stores canonical paths (macOS /var -> /private/var), so read
	// back what was stored instead of re-deriving it after the directory is gone
	// -- EvalSymlinks cannot resolve a path that no longer exists.
	reg := NewRegistry(svc.cfg.SvcDir())
	before, err := reg.List()
	if err != nil || len(before) != 3 {
		t.Fatalf("registry before prune = (%v, %v), want three entries", before, err)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	removed, err := svc.PruneMissing()
	if err != nil {
		t.Fatalf("PruneMissing: %v", err)
	}
	if len(removed) != 1 || removed[0] != before[2] {
		t.Fatalf("removed = %v, want only %s", removed, before[2])
	}
	list, err := reg.List()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{before[0], before[1]}
	if !reflect.DeepEqual(list, want) {
		t.Errorf("registry after prune = %v, want %v", list, want)
	}
	if _, statErr := os.Stat(filepath.Join(broken, FileName)); statErr != nil {
		t.Errorf("prune touched the broken project's file: %v", statErr)
	}

	// A second run has nothing to do and is not an error.
	again, err := svc.PruneMissing()
	if err != nil || len(again) != 0 {
		t.Errorf("second PruneMissing = (%v, %v), want empty and nil", again, err)
	}
}
