package gui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"svc/internal/appcore"
	"svc/internal/config"
	"svc/internal/project"
	"svc/internal/wailsrt"
)

// projectTestRT is a minimal wailsrt.Runtime for the bindings under test.
type projectTestRT struct{}

func (projectTestRT) Context() context.Context                                    { return context.Background() }
func (projectTestRT) EventsEmit(string, ...any)                                   {}
func (projectTestRT) OpenFileDialog(string, []wailsrt.FileFilter) (string, error) { return "", nil }
func (projectTestRT) OpenDirectoryDialog(string) (string, error)                  { return "", nil }
func (projectTestRT) Quit()                                                       {}

// newProjectTestApp builds an App around the real appcore service graph over a
// temp HOME, bootstrapped at LevelRead: every service exists (installer,
// project service) without EnsureSetup, so the test never edits a real shell rc
// or the registry PATH and therefore runs on all three CI platforms.
func newProjectTestApp(t *testing.T) (*App, *config.Config) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("SHELL", "")
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(filepath.Join(home, ".svc"))
	h := appcore.NewHome(cfg, []byte(`{"version":"0.0.0-dev"}`))
	core, err := h.Bootstrap(context.Background(), projectTestRT{}, appcore.LevelRead)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	return &App{cfg: cfg, installerSvc: core.Installer, projects: core.Projects}, cfg
}

// seedInstalled creates an empty installed version directory.
// canonical is the path the registry stores: symlinks resolved (macOS keeps
// t.TempDir() under /var, a link to /private/var).
func canonical(t *testing.T, dir string) string {
	t.Helper()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

func seedInstalled(t *testing.T, cfg *config.Config, sdkType, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(cfg.SdkDir(sdkType), version), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestProjectBindingsRoundTrip(t *testing.T) {
	app, cfg := newProjectTestApp(t)
	repo := filepath.Join(cfg.HomeDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}

	views, err := app.GetProjects()
	if err != nil || len(views) != 0 {
		t.Fatalf("GetProjects on a fresh home = (%v, %v), want empty", views, err)
	}

	// Registering only registers.
	if err := app.AddProject(repo); err != nil {
		t.Fatalf("AddProject: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); !os.IsNotExist(err) {
		t.Error("AddProject created a .svc.toml inside the project")
	}
	views, err = app.GetProjects()
	if err != nil || len(views) != 1 || views[0].Path != canonical(t, repo) || views[0].HasFile {
		t.Fatalf("GetProjects after AddProject = (%+v, %v)", views, err)
	}

	// A pin needs an installed version: the binding enforces the same rule as
	// `svc use`, so a stale window cannot pin something that is not there.
	if err := app.SetProjectPin(repo, "go", "1.23.0"); err == nil {
		t.Fatal("SetProjectPin accepted an uninstalled version")
	} else if !strings.Contains(err.Error(), "[svc:version-dir-missing]") {
		t.Fatalf("error = %v, want the version-dir-missing marker", err)
	}
	seedInstalled(t, cfg, "go", "1.23.0")
	if err := app.SetProjectPin(repo, "go", "1.23.0"); err != nil {
		t.Fatalf("SetProjectPin: %v", err)
	}
	views, err = app.GetProjects()
	if err != nil || len(views) != 1 || views[0].Pins["go"] != "1.23.0" || !views[0].HasFile {
		t.Fatalf("GetProjects after pin = (%+v, %v)", views, err)
	}
	if data, err := os.ReadFile(filepath.Join(repo, project.FileName)); err != nil || string(data) != "go = \"1.23.0\"\n" {
		t.Fatalf(".svc.toml = (%q, %v)", data, err)
	}

	// Unsetting leaves the registration and the file in place.
	if err := app.UnsetProjectPin(repo, "go"); err != nil {
		t.Fatalf("UnsetProjectPin: %v", err)
	}
	views, _ = app.GetProjects()
	if len(views) != 1 || len(views[0].Pins) != 0 || !views[0].HasFile {
		t.Fatalf("GetProjects after unset = %+v", views)
	}

	// Unregistering never deletes the repository's file.
	if err := app.RemoveProject(repo); err != nil {
		t.Fatalf("RemoveProject: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repo, project.FileName)); err != nil {
		t.Errorf("RemoveProject deleted the repository's .svc.toml: %v", err)
	}
	if views, _ := app.GetProjects(); len(views) != 0 {
		t.Errorf("GetProjects after RemoveProject = %+v, want empty", views)
	}
	if err := app.RemoveProject(repo); err == nil {
		t.Error("RemoveProject of an unregistered directory succeeded")
	}
}

// TestPruneProjectsBinding pins the window's clean-up binding: only projects
// whose directory is gone are unregistered, the returned slice is never nil
// (the TS side iterates it), and a project that still exists is left alone.
func TestPruneProjectsBinding(t *testing.T) {
	app, cfg := newProjectTestApp(t)
	keep := filepath.Join(cfg.HomeDir(), "keep")
	gone := filepath.Join(cfg.HomeDir(), "gone")
	for _, d := range []string{keep, gone} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range []string{keep, gone} {
		if err := app.AddProject(d); err != nil {
			t.Fatalf("AddProject(%s): %v", d, err)
		}
	}
	views, err := app.GetProjects()
	if err != nil || len(views) != 2 {
		t.Fatalf("GetProjects = (%+v, %v), want two", views, err)
	}
	if views[0].Missing || views[1].Missing {
		t.Fatalf("Missing flags = (%v, %v), want both false while both directories exist", views[0].Missing, views[1].Missing)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	views, err = app.GetProjects()
	if err != nil || len(views) != 2 {
		t.Fatalf("GetProjects after rm = (%+v, %v), want two", views, err)
	}
	if views[0].Missing || !views[1].Missing {
		t.Fatalf("Missing flags = (%v, %v), want (false, true) for keep, gone", views[0].Missing, views[1].Missing)
	}

	removed, err := app.PruneProjects()
	if err != nil {
		t.Fatalf("PruneProjects: %v", err)
	}
	if len(removed) != 1 || removed[0] != views[1].Path {
		t.Fatalf("removed = %v, want [%s]", removed, views[1].Path)
	}
	left, err := app.GetProjects()
	if err != nil || len(left) != 1 || left[0].Path != views[0].Path {
		t.Fatalf("GetProjects after prune = (%+v, %v), want only the kept project", left, err)
	}

	// Nothing left to prune: empty slice, no error.
	again, err := app.PruneProjects()
	if err != nil || again == nil || len(again) != 0 {
		t.Fatalf("second PruneProjects = (%v, %v), want empty non-nil slice and nil error", again, err)
	}
}
