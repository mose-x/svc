package gui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"svc/internal/cli"
	"svc/internal/project"
	"svc/internal/wailsrt"
)

type watchFakeRT struct {
	mu     sync.Mutex
	events []string
}

func (f *watchFakeRT) Context() context.Context { return context.Background() }
func (f *watchFakeRT) EventsEmit(name string, _ ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, name)
}
func (f *watchFakeRT) OpenFileDialog(string, []wailsrt.FileFilter) (string, error) {
	return "", nil
}
func (f *watchFakeRT) OpenDirectoryDialog(string) (string, error) { return "", nil }
func (f *watchFakeRT) Quit()                                      {}
func (f *watchFakeRT) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.events)
}

func TestStateSnapshotDetectsChanges(t *testing.T) {
	home, svc := t.TempDir(), t.TempDir()
	a := stateSnapshot(home, svc)
	if len(a) != 5 {
		t.Fatalf("snapshot has %d entries, want the five shared state files", len(a))
	}
	for i, v := range a {
		if v != 0 {
			t.Fatalf("missing files must contribute zero, got %v at %d", v, i)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc, "config.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	b := stateSnapshot(home, svc)
	if slices.Equal(b, a) {
		t.Fatal("a written config.json did not change the snapshot")
	}
	if !slices.Equal(b, stateSnapshot(home, svc)) {
		t.Fatal("snapshot not stable without writes")
	}
}

// TestStateSnapshotWatchesRegisteredProjectFiles is the half that keeps a
// hand-edited (or `svc use`-written) .svc.toml from going unnoticed: the
// registry file itself AND the pin file of every registered project are in
// the vector, so either one changing wakes the window.
func TestStateSnapshotWatchesRegisteredProjectFiles(t *testing.T) {
	home, svc := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(home, "repo")
	if err := os.MkdirAll(repo, 0755); err != nil {
		t.Fatal(err)
	}
	// Registering the project changes the snapshot (projects.json appears).
	before := stateSnapshot(home, svc)
	if err := project.NewRegistry(svc).Add(repo); err != nil {
		t.Fatal(err)
	}
	registered := stateSnapshot(home, svc)
	if len(registered) != len(before)+1 {
		t.Fatalf("snapshot grew to %d entries, want one more for the project's .svc.toml", len(registered))
	}
	if slices.Equal(registered, before) {
		t.Fatal("registering a project did not change the snapshot")
	}
	// Writing the pin file changes it again.
	pin := filepath.Join(repo, project.FileName)
	if err := os.WriteFile(pin, []byte("nodejs = \"20.11.0\"\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pinned := stateSnapshot(home, svc)
	if slices.Equal(pinned, registered) {
		t.Fatal("writing a project's .svc.toml did not change the snapshot")
	}
	if pinned[len(pinned)-1] == 0 {
		t.Fatal("the project's .svc.toml mtime was not recorded")
	}
}

func TestStateWatcherEmitsAfterAChangeAndSettles(t *testing.T) {
	home, svc := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	rt := &watchFakeRT{}
	reloads := 0
	cancel := startStateWatcher(context.Background(), rt, home, svc, func() { reloads++ })
	defer cancel()
	time.Sleep(1200 * time.Millisecond)
	if rt.count() != 0 {
		t.Fatalf("idle watcher emitted %d events", rt.count())
	}
	if err := os.WriteFile(filepath.Join(svc, "config.json"), []byte(`{"a":1}`), 0644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for rt.count() == 0 && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if rt.count() != 1 {
		t.Fatalf("want exactly one state-changed event, got %d", rt.count())
	}
	// Settled: no further events without further writes.
	time.Sleep(1500 * time.Millisecond)
	if rt.count() != 1 {
		t.Fatalf("watcher kept emitting after settling: %d", rt.count())
	}
	if rt.events[0] != cli.EventStateChanged {
		t.Errorf("event = %q, want %q", rt.events[0], cli.EventStateChanged)
	}
	if reloads != 1 {
		t.Errorf("reload called %d times, want 1 (before the emit)", reloads)
	}
}
