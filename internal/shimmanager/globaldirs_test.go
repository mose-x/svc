package shimmanager

import (
	"os"

	"path/filepath"
	"runtime"
	"strings"
	"svc/internal/config"
	"testing"
)

func TestGlobalToolDirsPerSdk(t *testing.T) {
	for _, sdkType := range []string{"golang", "rust", "dotnet", "dart", "flutter", "php"} {
		dirs := globalToolDirs(sdkType)
		if len(dirs) == 0 {
			t.Errorf("%s has no global tool dirs", sdkType)
		}
		for _, d := range dirs {
			if d.windows == "" || d.fallback == "" || d.suffix == "" {
				t.Errorf("%s dir %+v incomplete", sdkType, d)
			}
			line := d.unixPathLine()
			if !strings.HasPrefix(line, `export PATH="`) || !strings.HasSuffix(line, `:$PATH"`) {
				t.Errorf("%s unix line malformed: %s", sdkType, line)
			}
			if d.env != "" && !strings.Contains(line, "${"+d.env+":-") {
				t.Errorf("%s unix line ignores the %s override: %s", sdkType, d.env, line)
			}
			fish := d.fishLines()
			if d.env != "" && !strings.Contains(fish[0], "if set -q "+d.env) {
				t.Errorf("%s fish lines miss the override guard: %v", sdkType, fish)
			}
		}
	}
	for _, sdkType := range []string{"nodejs", "python", "jdk", "ruby", "perl", "android"} {
		if dirs := globalToolDirs(sdkType); len(dirs) != 0 {
			t.Errorf("%s claims global tool dirs %v; its installers write inside the version tree", sdkType, dirs)
		}
	}
}

// TestRcCarriesGlobalToolDirsOfActiveSdks pins the rc/fish regeneration: an
// active Go SDK adds the GOPATH/bin line, an inactive one does not, and the
// line disappears again once the SDK has no active version.
func TestRcCarriesGlobalToolDirsOfActiveSdks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the rc is a reference file on Windows; the registry reconcile has its own test")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(filepath.Join(home, ".svc"))
	m := New(cfg)
	versionDir := t.TempDir()
	writeExec(t, filepath.Join(versionDir, "go", "bin"), "go")
	if err := m.ConfigureSdk("golang", versionDir, []string{"go/bin"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := m.cfg.SetActiveVersion("golang", "1.22.0"); err != nil {
		t.Fatal(err)
	}
	if err := m.updateRcFile(); err != nil {
		t.Fatal(err)
	}
	rc, err := os.ReadFile(m.cfg.RcFilePath())
	if err != nil {
		t.Fatal(err)
	}
	want := `export PATH="${GOPATH:-$HOME/go}/bin:$PATH"`
	if !strings.Contains(string(rc), want) {
		t.Errorf("rc missing %s:\n%s", want, rc)
	}
	fish, err := os.ReadFile(filepath.Join(m.cfg.SvcDir(), "env.sh.fish"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(fish), "if set -q GOPATH") {
		t.Errorf("fish env missing the GOPATH guard:\n%s", fish)
	}

	// Deactivate: regeneration drops the line again.
	if err := m.cfg.ClearActiveVersion("golang"); err != nil {
		t.Fatal(err)
	}
	if err := m.updateRcFile(); err != nil {
		t.Fatal(err)
	}
	rc, _ = os.ReadFile(m.cfg.RcFilePath())
	if strings.Contains(string(rc), want) {
		t.Errorf("rc kept the global dir after deactivation:\n%s", rc)
	}
}
