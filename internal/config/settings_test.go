package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// TestSettingsLoad_KeepsDefaultsOnParseError is the M9 regression test: when
// settings.json is corrupt, the partially-parsed values must NOT leak into the
// in-memory settings — defaults must remain intact.
func TestSettingsLoad_KeepsDefaultsOnParseError(t *testing.T) {
	dir := t.TempDir()
	svcDir := filepath.Join(dir, ".svc")
	if err := os.MkdirAll(svcDir, 0755); err != nil {
		t.Fatal(err)
	}
	// Partial/invalid JSON: "theme" parses, then the trailing "language":
	// (no value) makes json.Unmarshal fail midway.
	if err := os.WriteFile(filepath.Join(svcDir, settingsFile), []byte(`{"theme":"dark","language":`), 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSettingsManager(dir)
	got := sm.Get()
	// Defaults must be intact, not partially-unmarshaled from the bad file.
	if got.Theme != "system" {
		t.Errorf("Theme: got %q, want default %q (partially-unmarshaled leak)", got.Theme, "system")
	}
	if got.Language != "zh" {
		t.Errorf("Language: got %q, want default %q", got.Language, "zh")
	}
	if got.DownloadThreads != 4 {
		t.Errorf("DownloadThreads: got %d, want default 4", got.DownloadThreads)
	}
	if got.FloatingMenu != FloatingMenuOff {
		t.Errorf("FloatingMenu: got %q, want default %q", got.FloatingMenu, FloatingMenuOff)
	}
}

// TestSettingsLoad_NormalizesFloatingMenu pins the three-way setting: an old
// settings.json without the field, or a hand-edited value no code path
// implements, must read back as the documented default "off", while the two
// real modes survive untouched.
func TestSettingsLoad_NormalizesFloatingMenu(t *testing.T) {
	cases := []struct {
		name string
		file string
		want string
	}{
		{"missing field (settings.json written before the setting existed)", `{"theme":"dark"}`, FloatingMenuOff},
		{"empty value", `{"floatingMenu":""}`, FloatingMenuOff},
		{"unknown value", `{"floatingMenu":"sidebar"}`, FloatingMenuOff},
		{"free", `{"floatingMenu":"free"}`, FloatingMenuFree},
		{"handle", `{"floatingMenu":"handle"}`, FloatingMenuHandle},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			svcDir := filepath.Join(dir, ".svc")
			if err := os.MkdirAll(svcDir, 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(svcDir, settingsFile), []byte(c.file), 0600); err != nil {
				t.Fatal(err)
			}
			if got := NewSettingsManager(dir).Get().FloatingMenu; got != c.want {
				t.Errorf("FloatingMenu = %q, want %q", got, c.want)
			}
		})
	}
}

// TestSettingsLoad_ValidJSON confirms a well-formed file loads into settings.
func TestSettingsLoad_ValidJSON(t *testing.T) {
	dir := t.TempDir()
	svcDir := filepath.Join(dir, ".svc")
	if err := os.MkdirAll(svcDir, 0755); err != nil {
		t.Fatal(err)
	}
	valid := []byte(`{"theme":"dark","language":"en","downloadThreads":8,"proxy":{"enabled":true,"mode":"custom","url":"http://127.0.0.1:7890","protocol":"http"}}`)
	if err := os.WriteFile(filepath.Join(svcDir, settingsFile), valid, 0600); err != nil {
		t.Fatal(err)
	}
	sm := NewSettingsManager(dir)
	got := sm.Get()
	if got.Theme != "dark" || got.Language != "en" || got.DownloadThreads != 8 {
		t.Errorf("unexpected settings: %+v", got)
	}
	if !got.Proxy.Enabled || got.Proxy.Mode != "custom" || got.Proxy.URL != "http://127.0.0.1:7890" {
		t.Errorf("proxy not loaded: %+v", got.Proxy)
	}
}

// TestSettingsLoad_MissingFile keeps defaults when there is no settings.json
// (fresh install / first run).
func TestSettingsLoad_MissingFile(t *testing.T) {
	dir := t.TempDir()
	sm := NewSettingsManager(dir)
	got := sm.Get()
	if got.Theme != "system" || got.Language != "zh" || got.DownloadThreads != 4 {
		t.Errorf("expected defaults, got %+v", got)
	}
}

// TestRecordAppPathWritesTheExecutablePath pins the Windows console shim's
// discovery contract: settings.json records the real (symlink-resolved) path
// of the running binary, and a second call is a no-op.
func TestRecordAppPathWritesTheExecutablePath(t *testing.T) {
	home := t.TempDir()
	sm := NewSettingsManager(home)
	if err := sm.RecordAppPath(); err != nil {
		t.Fatalf("RecordAppPath: %v", err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	if got := sm.Get().AppPath; got != want {
		t.Errorf("AppPath = %q, want the running executable %q", got, want)
	}
	data, err := os.ReadFile(filepath.Join(home, ".svc", "settings.json"))
	if err != nil {
		t.Fatalf("settings.json not written: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["appPath"] != want {
		t.Errorf("persisted appPath = %v, want %q", doc["appPath"], want)
	}
	if err := sm.RecordAppPath(); err != nil {
		t.Errorf("second RecordAppPath: %v", err)
	}
}

// TestRecordAppPathPreservesOtherSettings guards the read-modify-write: the
// shim's discovery path must not clobber theme/language/proxy etc.
func TestRecordAppPathPreservesOtherSettings(t *testing.T) {
	sm := NewSettingsManager(t.TempDir())
	if err := sm.Update(AppSettings{Theme: "dark", Language: "en", AppPath: "/old/location"}); err != nil {
		t.Fatal(err)
	}
	if err := sm.RecordAppPath(); err != nil {
		t.Fatal(err)
	}
	s := sm.Get()
	if s.Theme != "dark" || s.Language != "en" {
		t.Errorf("RecordAppPath clobbered settings: theme=%q language=%q", s.Theme, s.Language)
	}
	if s.AppPath == "/old/location" || s.AppPath == "" {
		t.Errorf("AppPath = %q, want the running executable", s.AppPath)
	}
}

// TestSettingsReloadPicksUpExternalWrites pins the cross-process contract:
// the CLI writes settings.json behind the GUI's back; Reload must answer from
// disk, not the in-memory snapshot.
func TestSettingsReloadPicksUpExternalWrites(t *testing.T) {
	home := t.TempDir()
	sm := NewSettingsManager(home)
	if err := sm.Update(AppSettings{Theme: "dark", DownloadThreads: 4}); err != nil {
		t.Fatal(err)
	}
	external := AppSettings{Theme: "light", Language: "en", DownloadThreads: 8}
	data, err := json.Marshal(external)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".svc", "settings.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if got := sm.Get().DownloadThreads; got != 4 {
		t.Fatalf("pre-reload threads = %d, want the cached 4", got)
	}
	sm.Reload()
	s := sm.Get()
	if s.DownloadThreads != 8 || s.Theme != "light" || s.Language != "en" {
		t.Errorf("post-reload settings = %+v, want the external write", s)
	}
}
