package gui

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"svc/internal/cli"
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
	if a != [4]int64{} {
		t.Fatalf("missing files must contribute zero, got %v", a)
	}
	if err := os.MkdirAll(filepath.Join(home, ".svc"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc, "config.json"), []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	b := stateSnapshot(home, svc)
	if b == a {
		t.Fatal("a written config.json did not change the snapshot")
	}
	if b != stateSnapshot(home, svc) {
		t.Fatal("snapshot not stable without writes")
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
