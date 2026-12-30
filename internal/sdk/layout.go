package sdk

import (
	"fmt"
	"maps"
	"slices"
)

// Layout is the declarative install layout of one SDK: where its commands live
// after extraction, which environment variables point at it, how an install is
// verified, and whether the archive's single top-level directory is stripped.
//
// Every field is a map keyed by GOOS with a "default" entry, because the layouts
// really do differ by platform -- Node.js puts node.exe in the archive root on
// Windows and in bin/ elsewhere, Temurin ships a macOS bundle layout, Python's
// Windows archive has no bin/ layer. Expressing that as data rather than as an
// if-runtime.GOOS in each fetcher is what lets a new SDK be described without
// writing Go.
//
// The accessors take goos as a parameter instead of reading runtime.GOOS, so
// all three platforms' answers are testable on any host -- the same discipline
// the rest of this package follows for arch-dependent logic.
type Layout struct {
	// BinDirs lists the bin directories relative to the version root, in
	// priority order: earlier dirs win on command-name conflicts. An empty
	// string means the version root itself.
	BinDirs map[string][]string `json:"binDirs"`
	// Env maps variable name to a path relative to the version root; an empty
	// value means the root itself (JAVA_HOME, GOROOT, ...).
	Env map[string]map[string]string `json:"env"`
	// Verify is the command and arguments that prove an install works.
	Verify map[string]VerifySpec `json:"verify"`
	// StripTopDir says whether extraction removes the archive's single
	// top-level directory.
	StripTopDir map[string]bool `json:"stripTopDir"`
}

// VerifySpec is one platform's verification command.
type VerifySpec struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// platformDefault is the map key every platform map must carry.
const platformDefault = "default"

// knownPlatforms are the GOOS values a platform map may name. A typo like
// "window" would otherwise resolve to the default silently, which is exactly
// the kind of mistake data-driven configuration invites.
var knownPlatforms = map[string]bool{
	platformDefault: true,
	"windows":       true,
	"darwin":        true,
	"linux":         true,
}

// platformValue resolves a per-GOOS map: the exact platform wins, the default
// is the fallback.
func platformValue[T any](m map[string]T, goos string) (T, bool) {
	if v, ok := m[goos]; ok {
		return v, true
	}
	v, ok := m[platformDefault]
	return v, ok
}

func validateLayout(id SdkType, l Layout) error {
	if len(l.BinDirs) == 0 {
		return fmt.Errorf("sdk: %q has no bin directories", id)
	}
	if _, ok := l.BinDirs[platformDefault]; !ok {
		return fmt.Errorf("sdk: %q has no default bin directories", id)
	}
	if _, ok := l.StripTopDir[platformDefault]; !ok {
		return fmt.Errorf("sdk: %q has no default stripTopDir", id)
	}
	spec, ok := l.Verify[platformDefault]
	if !ok || spec.Command == "" {
		return fmt.Errorf("sdk: %q has no default verify command", id)
	}
	for _, m := range []struct {
		name string
		keys []string
	}{
		{"binDirs", mapKeys(l.BinDirs)},
		{"env", mapKeys(l.Env)},
		{"verify", mapKeys(l.Verify)},
		{"stripTopDir", mapKeys(l.StripTopDir)},
	} {
		for _, key := range m.keys {
			if !knownPlatforms[key] {
				return fmt.Errorf("sdk: %q has %s for unknown platform %q", id, m.name, key)
			}
		}
	}
	for goos, spec := range l.Verify {
		if spec.Command == "" {
			return fmt.Errorf("sdk: %q has an empty verify command for %q", id, goos)
		}
	}
	return nil
}

func mapKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// BinDirs lists the SDK's bin directories on goos, in priority order.
func (c *Catalog) BinDirs(t SdkType, goos string) []string {
	def, ok := c.defs[t]
	if !ok {
		return nil
	}
	dirs, _ := platformValue(def.Layout.BinDirs, goos)
	return slices.Clone(dirs)
}

// EnvVars lists the extra environment variables an active SDK needs on goos.
// An SDK that needs none returns nil, which is what the fetchers returned before
// this became data and what callers range over.
func (c *Catalog) EnvVars(t SdkType, goos string) map[string]string {
	def, ok := c.defs[t]
	if !ok {
		return nil
	}
	env, _ := platformValue(def.Layout.Env, goos)
	if len(env) == 0 {
		return nil
	}
	return maps.Clone(env)
}

// VerifyCommand is the command and arguments that prove an install works on
// goos.
func (c *Catalog) VerifyCommand(t SdkType, goos string) (string, []string) {
	def, ok := c.defs[t]
	if !ok {
		return "", nil
	}
	spec, _ := platformValue(def.Layout.Verify, goos)
	return spec.Command, slices.Clone(spec.Args)
}

// StripArchiveTopDir says whether extraction strips the archive's single
// top-level directory on goos.
func (c *Catalog) StripArchiveTopDir(t SdkType, goos string) bool {
	def, ok := c.defs[t]
	if !ok {
		return false
	}
	strip, _ := platformValue(def.Layout.StripTopDir, goos)
	return strip
}

// GlobalToolDir is a user-global directory an SDK's own installers write tools
// into, OUTSIDE the version tree: go install -> GOPATH/bin, cargo install ->
// CARGO_HOME/bin, dotnet tool install -g -> ~/.dotnet/tools, pub global activate
// -> ~/.pub-cache/bin, composer global require -> COMPOSER_HOME/vendor/bin.
//
// These are cross-version by design, so shimmanager gives them plain PATH
// entries while the SDK is active and never shims (which route per version).
// The rendering stays in shimmanager; the facts live here.
type GlobalToolDir struct {
	// Env is the optional override variable POSIX shells honour.
	Env string `json:"env,omitempty"`
	// Fallback is the POSIX default, $HOME-relative.
	Fallback string `json:"fallback"`
	// Suffix is appended to Env/Fallback.
	Suffix string `json:"suffix"`
	// Windows is the literal REG_EXPAND_SZ entry.
	Windows string `json:"windows"`
}

// GlobalToolDirs lists one SDK's global tool directories, empty for the SDKs
// whose installers never write outside the version tree.
func (c *Catalog) GlobalToolDirs(t SdkType) []GlobalToolDir {
	def, ok := c.defs[t]
	if !ok {
		return nil
	}
	return slices.Clone(def.GlobalToolDirs)
}

// GlobalDirSdkTypes enumerates every SDK with global tool directories, sorted,
// so the Windows PATH reconcile can drop entries of SDKs that are no longer
// active (or no longer known). It is derived from the data rather than listed a
// second time, which is how the list used to drift from the switch above it.
func (c *Catalog) GlobalDirSdkTypes() []string {
	var out []string
	for _, id := range c.order {
		if len(c.defs[id].GlobalToolDirs) > 0 {
			out = append(out, string(id))
		}
	}
	slices.Sort(out)
	return out
}
