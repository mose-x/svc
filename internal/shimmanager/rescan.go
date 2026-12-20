package shimmanager

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"sync"

	"svc/internal/logger"
)

// scannedCmd is one executable command found in an SDK's bin directories.
type scannedCmd struct {
	name string
	ext  string
}

// scanBinCommands lists the commands an SDK's bin directories actually hold,
// deduped by name (first dir wins), with the same rules createShimsForDirs
// applies at install time: classifyExecutable plus the Unix exec bit. It is
// read-only -- the reconcile below decides what to create or remove.
func scanBinCommands(versionDir string, binDirs []string) []scannedCmd {
	seen := map[string]bool{}
	var out []scannedCmd
	for _, binDir := range binDirs {
		binPath := versionDir
		if binDir != "" {
			binPath = filepath.Join(versionDir, binDir)
		}
		entries, err := os.ReadDir(binPath)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			cmdName, ext, ok := classifyExecutable(entry.Name())
			if !ok || seen[cmdName] {
				continue
			}
			if runtime.GOOS != "windows" {
				info, err := entry.Info()
				if err != nil || info.Mode().Perm()&0111 == 0 {
					continue
				}
			}
			seen[cmdName] = true
			out = append(out, scannedCmd{cmdName, ext})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

// shimDiff is the three-way difference between the bin directories, the
// commands mapping and the shim files on disk. add covers both "bin has it,
// mapping does not" (pip/npm installed a tool after the install-time snapshot)
// and "mapping has it, shim file does not"; remove covers "mapping has it, bin
// does not" (a tool was uninstalled or the version dir was reset).
type shimDiff struct {
	add    []string
	remove []string
}

// diffShims is pure so every direction of the reconcile is table-testable.
func diffShims(bin []scannedCmd, mapped []string, hasFile func(string) bool) shimDiff {
	inBin := map[string]bool{}
	for _, c := range bin {
		inBin[c.name] = true
	}
	inMapped := map[string]bool{}
	for _, c := range mapped {
		inMapped[c] = true
	}
	var d shimDiff
	for _, c := range bin {
		if !inMapped[c.name] || !hasFile(c.name) {
			d.add = append(d.add, c.name)
		}
	}
	for _, c := range mapped {
		if !inBin[c] {
			d.remove = append(d.remove, c)
		}
	}
	sort.Strings(d.add)
	sort.Strings(d.remove)
	return d
}

// shimFileExists reports whether any platform variant of the shim file is on
// disk, mirroring removeShim's variant list.
func (m *Manager) shimFileExists(cmd string) bool {
	dir := m.cfg.ShimsDir()
	if _, err := os.Stat(filepath.Join(dir, cmd)); err == nil {
		return true
	}
	if runtime.GOOS == "windows" {
		for _, ext := range []string{".exe", ".cmd", ".bat"} {
			if _, err := os.Stat(filepath.Join(dir, cmd+ext)); err == nil {
				return true
			}
		}
	}
	return false
}

// lastRescan records what the most recent RescanSdk changed per SDK, so a
// diagnostic running after the write-level startup heal (doctor) can still
// report what was repaired instead of seeing only the healed state.
var lastRescan = struct {
	sync.Mutex
	bySdk map[string]shimDiff
}{bySdk: map[string]shimDiff{}}

// LastRescanChanges returns what the most recent rescan of sdkType changed.
func (m *Manager) LastRescanChanges(sdkType string) ([]string, []string) {
	lastRescan.Lock()
	defer lastRescan.Unlock()
	d := lastRescan.bySdk[sdkType]
	return d.add, d.remove
}

// RescanSdk reconciles one SDK's recorded shims with what its version
// directory actually contains: commands installed after the install-time
// snapshot (pip install ruff, npm install -g ...) gain a hardlink shim and a
// mapping entry, stale entries lose both. The whole read-diff-write runs under
// the shims.json cross-process lock. An SDK with no recorded entry is left
// alone -- ConfigureSdk owns creation. Returns what changed.
func (m *Manager) RescanSdk(sdkType, versionDir string, binDirs []string) ([]string, []string, error) {
	var added, removed []string
	err := withShimsConfigLock(m.cfg.SvcDir(), func() error {
		cfg, err := m.loadShimConfig()
		if err != nil {
			return err
		}
		if _, ok := cfg.SdkTypes[sdkType]; !ok {
			return nil
		}
		bin := scanBinCommands(versionDir, binDirs)
		var mapped []string
		for c, t := range cfg.Commands {
			if t == sdkType {
				mapped = append(mapped, c)
			}
		}
		d := diffShims(bin, mapped, m.shimFileExists)
		if len(d.add) == 0 && len(d.remove) == 0 {
			return nil
		}
		for _, c := range d.remove {
			m.removeShim(c)
			delete(cfg.Commands, c)
			removed = append(removed, c)
		}
		for _, sc := range bin {
			if !slices.Contains(d.add, sc.name) {
				continue
			}
			if err := m.createShimFor(sc.name, sc.ext); err != nil {
				logger.Warn("Rescan: failed to create shim for %s: %v", sc.name, err)
				continue
			}
			cfg.Commands[sc.name] = sdkType
			added = append(added, sc.name)
		}
		if len(added) == 0 && len(removed) == 0 {
			return nil
		}
		if err := m.saveShimConfig(m.cfg.ShimsConfigPath(), cfg); err != nil {
			return err
		}
		lastRescan.Lock()
		lastRescan.bySdk[sdkType] = shimDiff{add: added, remove: removed}
		lastRescan.Unlock()
		// One detailed trail for every rescue path (startup, doctor, switch,
		// pkg): names, not just counts, so an operator can see exactly which
		// commands appeared or went stale.
		logger.Info("Shim rescan for %s: added %v, removed %v", sdkType, added, removed)
		return nil
	})
	return added, removed, err
}
