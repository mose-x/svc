package gui

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"

	"svc/internal/logger"
	"svc/internal/project"
	"svc/internal/wailsrt"
)

// The CLI and the GUI are two processes sharing one on-disk state; nothing
// pushes a change across that boundary. The watcher closes the gap: it stats
// the four state files once a second and, after a short quiet period, emits
// svc:state-changed so every open view refetches. A CLI install therefore
// shows up in the window without a restart (and without the user remembering
// the refresh button).
//
// stat polling rather than fsnotify on purpose: no new dependency, no inotify
// watch limits, identical behaviour on all three platforms, and a missed
// event is impossible because the next tick re-converges. The cost is four
// stats per second.
const (
	watchTick     = time.Second
	watchDebounce = 400 * time.Millisecond
)

// stateSnapshot is the mtime vector of the shared state files. state.rev and
// settings.json live at the fixed <home>/.svc; config.json, shims.json and the
// project registry follow the (possibly custom) install dir. After those five
// come the .svc.toml of every registered project, in registration order: a
// pin edited by hand in an editor, or written by `svc use` in a terminal, is
// a change to the window's Projects page like any other. Missing files
// contribute zero.
func stateSnapshot(homeDir, svcDir string) []int64 {
	paths := []string{
		filepath.Join(homeDir, ".svc", "state.rev"),
		filepath.Join(svcDir, "config.json"),
		filepath.Join(svcDir, "shims.json"),
		filepath.Join(homeDir, ".svc", "settings.json"),
		filepath.Join(svcDir, project.RegistryFile),
	}
	for _, dir := range registeredProjects(svcDir) {
		paths = append(paths, filepath.Join(dir, project.FileName))
	}
	snap := make([]int64, len(paths))
	for i, p := range paths {
		if info, err := os.Stat(p); err == nil {
			snap[i] = info.ModTime().UnixNano()
		}
	}
	return snap
}

// registeredProjects reads the project registry for the watcher. A corrupt or
// missing registry is "no projects to watch" here rather than an error: the
// registry file is itself in the snapshot above, so the write that repairs it
// wakes the watcher on the next tick.
func registeredProjects(svcDir string) []string {
	dirs, err := project.NewRegistry(svcDir).List()
	if err != nil {
		return nil
	}
	return dirs
}

// startStateWatcher emits cli.EventStateChanged after the shared state settles
// following a change. The returned cancel stops it (application shutdown).
func startStateWatcher(ctx context.Context, rt wailsrt.Runtime, homeDir, svcDir string, reload func()) context.CancelFunc {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(watchTick)
		defer ticker.Stop()
		prev := stateSnapshot(homeDir, svcDir)
		var pendingSince time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				cur := stateSnapshot(homeDir, svcDir)
				if !slices.Equal(cur, prev) {
					prev = cur
					pendingSince = time.Now()
				}
				// Trailing debounce: a CLI install writes several files in
				// bursts; emit once after the burst settles, not per file.
				if !pendingSince.IsZero() && time.Since(pendingSince) >= watchDebounce {
					pendingSince = time.Time{}
					// The GUI caches config/settings in memory; reload from
					// disk BEFORE the frontend refetches, or every binding
					// would answer from the stale pre-CLI snapshot.
					if reload != nil {
						reload()
					}
					logger.Info("Shared state changed, notifying the GUI")
					rt.EventsEmit("svc:state-changed") // == cli.EventStateChanged; literal for the events guard
				}
			}
		}
	}()
	return cancel
}
