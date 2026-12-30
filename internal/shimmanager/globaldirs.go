package shimmanager

import (
	"fmt"
	"sort"

	"svc/internal/sdk"
)

// globalToolDir is a user-global directory an SDK's own installers write
// tools into, OUTSIDE the version tree: go install -> GOPATH/bin, cargo
// install -> CARGO_HOME/bin, dotnet tool install -g -> ~/.dotnet/tools,
// pub global activate -> ~/.pub-cache/bin, composer global require ->
// COMPOSER_HOME/vendor/bin. These are cross-version by design, so they get
// plain PATH entries (never shims, which route per version): the rc/registry
// adds them while the SDK is active and drops them when it is not.
type globalToolDir struct {
	env      string // optional override variable (POSIX shells)
	fallback string // POSIX default, $HOME-relative
	suffix   string // path suffix appended to env/fallback
	windows  string // literal REG_EXPAND_SZ entry
}

// globalToolDirs lists the global tool directories of one SDK, empty for SDKs
// whose installers never write outside the version tree.
//
// The facts live in internal/sdk/registry.json, next to the SDK's name, endpoint
// and install layout, so adding an SDK is one edit in one file. The rendering
// below stays here: it is shell syntax, not SDK data.
func globalToolDirs(sdkType string) []globalToolDir {
	dirs := sdk.DefaultCatalog().GlobalToolDirs(sdk.SdkType(sdkType))
	if len(dirs) == 0 {
		return nil
	}
	out := make([]globalToolDir, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, globalToolDir{env: d.Env, fallback: d.Fallback, suffix: d.Suffix, windows: d.Windows})
	}
	return out
}

// globalDirSdkTypes enumerates every SDK with global tool directories, so
// the Windows PATH reconcile can drop entries of SDKs that are no longer
// active (or no longer known). Derived from the registry rather than listed a
// second time.
var globalDirSdkTypes = sdk.DefaultCatalog().GlobalDirSdkTypes()

// unixPathLine renders the POSIX export line. The ${VAR:-default} form stays
// inside double quotes so the shell expands it at source time, honouring a
// user-set GOPATH/CARGO_HOME/COMPOSER_HOME.
func (d globalToolDir) unixPathLine() string {
	if d.env != "" {
		return fmt.Sprintf(`export PATH="${%s:-%s}%s:$PATH"`, d.env, d.fallback, d.suffix)
	}
	return fmt.Sprintf(`export PATH="%s%s:$PATH"`, d.fallback, d.suffix)
}

// fishLines renders the fish equivalent. fish has no ${VAR:-default}, so an
// override variable gets an explicit set -q guard.
func (d globalToolDir) fishLines() []string {
	if d.env != "" {
		return []string{
			fmt.Sprintf("if set -q %s", d.env),
			fmt.Sprintf("    set -gx PATH $%s%s $PATH", d.env, d.suffix),
			"else",
			fmt.Sprintf("    set -gx PATH %s%s $PATH", d.fallback, d.suffix),
			"end",
		}
	}
	return []string{fmt.Sprintf("set -gx PATH %s%s $PATH", d.fallback, d.suffix)}
}

// activeGlobalToolDirs collects the directories of every recorded SDK with
// an active version, in deterministic order.
func (m *Manager) activeGlobalToolDirs() []globalToolDir {
	cfg, _ := m.loadShimConfig()
	types := make([]string, 0, len(cfg.SdkTypes))
	for t := range cfg.SdkTypes {
		if m.cfg.GetActiveVersion(t) != "" {
			types = append(types, t)
		}
	}
	sort.Strings(types)
	var out []globalToolDir
	for _, t := range types {
		out = append(out, globalToolDirs(t)...)
	}
	return out
}
