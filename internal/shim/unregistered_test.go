package shim

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// withArgs swaps os.Args for one call and restores it afterwards.
func withArgs(t *testing.T, args []string) {
	t.Helper()
	old := os.Args
	os.Args = args
	t.Cleanup(func() { os.Args = old })
}

func seedShimsHome(t *testing.T, commands map[string]string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".svc")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"commands":{`
	first := true
	for c, sdkType := range commands {
		if !first {
			cfg += ","
		}
		first = false
		cfg += `"` + c + `":"` + sdkType + `"`
	}
	cfg += `},"sdkTypes":{}}`
	if err := os.WriteFile(filepath.Join(dir, "shims.json"), []byte(cfg), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestUnregisteredShimCommand(t *testing.T) {
	seedShimsHome(t, map[string]string{"node": "nodejs"})
	wrapper := "/home/x/.svc/shims/svc-shim"
	if runtime.GOOS == "windows" {
		wrapper += ".exe"
	}
	for _, tc := range []struct {
		name string
		args []string
		want string
		ok   bool
	}{
		{"registered hardlink is Run's business", []string{"/home/x/.svc/shims/node", "-v"}, "", false},
		{"unregistered hardlink is refused", []string{"/home/x/.svc/shims/ruff", "--version"}, "ruff", true},
		{"app name is the CLI", []string{"/Users/x/.local/bin/svc", "--version"}, "", false},
		{"wails binding generator is tooling", []string{"/tmp/go-build/wailsbindings"}, "", false},
		{"wrapper mode registered", []string{wrapper, "node", "-v"}, "", false},
		{"wrapper mode unregistered", []string{wrapper, "ruff", "--version"}, "ruff", true},
		{"no command name", []string{wrapper}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withArgs(t, tc.args)
			got, ok := UnregisteredShimCommand()
			if ok != tc.ok || got != tc.want {
				t.Errorf("UnregisteredShimCommand() = (%q, %v), want (%q, %v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// TestUnregisteredShimCommandWithoutHome: no shims.json at all must not panic
// and must not claim a registration it cannot read.
func TestUnregisteredShimCommandWithoutHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	withArgs(t, []string{"/x/shims/ruff", "--version"})
	if _, ok := UnregisteredShimCommand(); ok {
		t.Error("an unreadable config must not produce a refusal claim")
	}
}
