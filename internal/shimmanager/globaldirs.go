package shimmanager

import (
	"fmt"
	"sort"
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

// globalToolDirs lists the global tool directories of one SDK, empty for
// SDKs whose installers never write outside the version tree.
func globalToolDirs(sdkType string) []globalToolDir {
	switch sdkType {
	case "golang":
		return []globalToolDir{{env: "GOPATH", fallback: "$HOME/go", suffix: "/bin", windows: `%USERPROFILE%\go\bin`}}
	case "rust":
		return []globalToolDir{{env: "CARGO_HOME", fallback: "$HOME/.cargo", suffix: "/bin", windows: `%USERPROFILE%\.cargo\bin`}}
	case "dotnet":
		return []globalToolDir{{fallback: "$HOME/.dotnet", suffix: "/tools", windows: `%USERPROFILE%\.dotnet\tools`}}
	case "dart", "flutter":
		return []globalToolDir{{fallback: "$HOME/.pub-cache", suffix: "/bin", windows: `%LOCALAPPDATA%\Pub\Cache\bin`}}
	case "php":
		return []globalToolDir{{env: "COMPOSER_HOME", fallback: "$HOME/.config/composer", suffix: "/vendor/bin", windows: `%APPDATA%\Composer\vendor\bin`}}
	}
	return nil
}

// globalDirSdkTypes enumerates every SDK with global tool directories, so
// the Windows PATH reconcile can drop entries of SDKs that are no longer
// active (or no longer known).
var globalDirSdkTypes = []string{"dart", "dotnet", "flutter", "golang", "php", "rust"}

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
