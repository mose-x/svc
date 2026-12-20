package shim

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The svc console shim (Windows shims/svc.exe) forwards to the app binary.
// These tests pin the forwarding decision and the discovery order without
// spawning anything: execBinary itself is covered by exec_windows_test.go.

func TestIsSvcForward(t *testing.T) {
	for _, tc := range []struct {
		command, goos string
		want          bool
	}{
		{"svc", "windows", true},
		{"SVC", "windows", true},
		{"svc", "linux", true},
		{"SVC", "linux", false},
		{"sdkversioncontrol", "windows", true},
		{"node", "windows", false},
		{"svc-shim", "windows", false},
		{"", "windows", false},
	} {
		if got := isSvcForward(tc.command, tc.goos); got != tc.want {
			t.Errorf("isSvcForward(%q, %q) = %v, want %v", tc.command, tc.goos, got, tc.want)
		}
	}
}

func TestAppBinaryCandidates(t *testing.T) {
	env := map[string]string{"ProgramFiles": `C:\Program Files`}
	getenv := func(k string) string { return env[k] }

	got := appBinaryCandidates(`D:\Apps\SVC\svc.exe`, "windows", getenv)
	want := []string{`D:\Apps\SVC\svc.exe`, `C:\Program Files\SVC\svc.exe`}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("recorded+windows = %v, want %v", got, want)
	}
	// Recorded path only on Unix; no ProgramFiles fallback there.
	got = appBinaryCandidates("/Applications/svc.app/Contents/MacOS/svc", "darwin", getenv)
	if len(got) != 1 || got[0] != "/Applications/svc.app/Contents/MacOS/svc" {
		t.Errorf("darwin = %v, want the recorded path only", got)
	}
	// Nothing recorded: windows still has the NSIS default, unix has nothing.
	got = appBinaryCandidates("", "windows", getenv)
	if len(got) != 1 || got[0] != `C:\Program Files\SVC\svc.exe` {
		t.Errorf("empty recorded windows = %v, want the NSIS default", got)
	}
	if got = appBinaryCandidates("", "linux", getenv); len(got) != 0 {
		t.Errorf("empty recorded linux = %v, want none", got)
	}
	// Missing ProgramFiles env must not produce a relative candidate.
	if got = appBinaryCandidates("", "windows", func(string) string { return "" }); len(got) != 0 {
		t.Errorf("no ProgramFiles = %v, want none", got)
	}
}

func TestResolveAppBinaryUsesTheRecordedPath(t *testing.T) {
	home := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
	} else {
		t.Setenv("HOME", home)
	}
	app := filepath.Join(home, "svc-app")
	if err := os.WriteFile(app, []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	settings := `{"appPath": ` + quoteJSON(app) + `}`
	if err := os.WriteFile(filepath.Join(home, ".svc", "settings.json"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveAppBinary()
	if err != nil || got != app {
		t.Fatalf("resolveAppBinary = (%q, %v), want the recorded path %q", got, err, app)
	}
}

func TestResolveAppBinaryFallsBackToTheDefaultInstallDir(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the NSIS default install dir fallback is Windows-only")
	}
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	pf := filepath.Join(home, "ProgramFiles")
	t.Setenv("ProgramFiles", pf)
	app := filepath.Join(pf, "SVC", "svc.exe")
	if err := os.MkdirAll(filepath.Dir(app), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(app, []byte("fake"), 0755); err != nil {
		t.Fatal(err)
	}
	// A stale recorded path must not win over an existing default install.
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	settings := `{"appPath": ` + quoteJSON(filepath.Join(home, "moved-away.exe")) + `}`
	if err := os.WriteFile(filepath.Join(home, ".svc", "settings.json"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	got, err := resolveAppBinary()
	if err != nil || got != app {
		t.Fatalf("resolveAppBinary = (%q, %v), want the default install %q", got, err, app)
	}
}

func TestResolveAppBinaryErrorsWhenNothingExists(t *testing.T) {
	home := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", home)
		t.Setenv("ProgramFiles", filepath.Join(home, "empty-pf"))
	} else {
		t.Setenv("HOME", home)
	}
	_, err := resolveAppBinary()
	if err == nil || !strings.Contains(err.Error(), "svc init") {
		t.Fatalf("resolveAppBinary error = %v, want an actionable message mentioning 'svc init'", err)
	}
}

// quoteJSON renders s as a JSON string (windows paths carry backslashes).
func quoteJSON(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		if r == '\\' || r == '"' {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	b.WriteByte('"')
	return b.String()
}
