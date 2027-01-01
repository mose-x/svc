package shim

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// seededSvcHome lays down the two files resolveVersion reads: config.json with
// the given global active versions, under a temp SVC home.
func seededSvcHome(t *testing.T, active map[string]string) string {
	t.Helper()
	svcHome := t.TempDir()
	body := `{"activeVersions":{`
	first := true
	for sdkType, version := range active {
		if !first {
			body += ","
		}
		first = false
		body += `"` + sdkType + `":"` + version + `"`
	}
	body += `}}`
	if err := os.WriteFile(filepath.Join(svcHome, "config.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return svcHome
}

// seededProject writes home/repo/.svc.toml (with a .git directory beside it)
// and returns the repo root.
func seededProject(t *testing.T, home, content string) string {
	t.Helper()
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".svc.toml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestResolveVersionPrefersTheProjectPin(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, map[string]string{"go": "1.22.0"})
	repo := seededProject(t, home, "go = \"1.23.0\"\n")
	deep := filepath.Join(repo, "sub", "deep")
	if err := os.MkdirAll(deep, 0o755); err != nil {
		t.Fatal(err)
	}

	version, pinFile, err := resolveVersion(svcHome, "go", deep, home)
	if err != nil {
		t.Fatalf("resolveVersion: %v", err)
	}
	if version != "1.23.0" || pinFile != filepath.Join(repo, ".svc.toml") {
		t.Fatalf("resolveVersion = (%q, %q), want the pinned 1.23.0 from the repo file", version, pinFile)
	}
}

func TestResolveVersionFallsBackToGlobalWithoutAProject(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, map[string]string{"go": "1.22.0"})
	plain := filepath.Join(home, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	version, pinFile, err := resolveVersion(svcHome, "go", plain, home)
	if err != nil {
		t.Fatalf("resolveVersion: %v", err)
	}
	if version != "1.22.0" || pinFile != "" {
		t.Fatalf("resolveVersion = (%q, %q), want the global 1.22.0 with no pin file", version, pinFile)
	}
}

func TestResolveVersionIgnoresAPinForAnotherSdk(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, map[string]string{"go": "1.22.0"})
	repo := seededProject(t, home, "nodejs = \"20.11.0\"\n")
	version, pinFile, err := resolveVersion(svcHome, "go", repo, home)
	if err != nil {
		t.Fatalf("resolveVersion: %v", err)
	}
	if version != "1.22.0" || pinFile != "" {
		t.Fatalf("resolveVersion = (%q, %q), want the global go version and no pin", version, pinFile)
	}
}

func TestResolveVersionANeverIgnoresTheHomeDirectoryFile(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, map[string]string{"go": "1.22.0"})
	if err := os.WriteFile(filepath.Join(home, ".svc.toml"), []byte("go = \"1.99.0\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(home, "plain")
	if err := os.MkdirAll(plain, 0o755); err != nil {
		t.Fatal(err)
	}
	version, _, err := resolveVersion(svcHome, "go", plain, home)
	if err != nil || version != "1.22.0" {
		t.Fatalf("resolveVersion = (%q, %v); $HOME/.svc.toml must not pin anything", version, err)
	}
}

func TestResolveVersionUsesAPinWithNoGlobalVersion(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, nil)
	repo := seededProject(t, home, "go = \"1.23.0\"\n")
	version, pinFile, err := resolveVersion(svcHome, "go", repo, home)
	if err != nil {
		t.Fatalf("resolveVersion: %v", err)
	}
	if version != "1.23.0" || pinFile == "" {
		t.Fatalf("resolveVersion = (%q, %q); a pin must work with no global active version", version, pinFile)
	}
}

func TestResolveVersionRefusesAMalformedFile(t *testing.T) {
	home := t.TempDir()
	svcHome := seededSvcHome(t, map[string]string{"go": "1.22.0"})
	repo := seededProject(t, home, "go = 1.23.0\n") // unquoted: invalid
	version, pinFile, err := resolveVersion(svcHome, "go", repo, home)
	if err == nil {
		t.Fatalf("resolveVersion = (%q, %q, nil); a malformed .svc.toml must be an error", version, pinFile)
	}
	if !strings.Contains(err.Error(), ".svc.toml") {
		t.Errorf("error %q does not name the file", err)
	}
}

func TestMissingPinMessageNamesTheExactInstallCommand(t *testing.T) {
	msg := missingPinMessage("nodejs", "20.11.0", "/repo/.svc.toml")
	for _, want := range []string{"nodejs", "20.11.0", "/repo/.svc.toml", "svc install nodejs 20.11.0"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
}
