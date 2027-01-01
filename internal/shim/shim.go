package shim

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"svc/internal/project"
)

// ShimConfig is the shims.json structure that maps commands to SDK types
type ShimConfig struct {
	Commands map[string]string       `json:"commands"` // command name -> sdkType
	SdkTypes map[string]SdkShimEntry `json:"sdkTypes"` // sdkType -> config
}

// SdkShimEntry describes how to route a command for a given SDK type
type SdkShimEntry struct {
	BinDirs []string          `json:"binDirs"` // relative bin dirs (e.g. ["bin"], ["go/bin"], ["cargo/bin","rustc/bin"]); "" = versionDir itself
	EnvVars map[string]string `json:"envVars"` // key -> relative path ("" = versionDir itself)
}

// svcConfig is the config.json structure (partial, only what the shim needs)
type svcConfig struct {
	ActiveVersions map[string]string `json:"activeVersions"`
}

// settings is the settings.json structure (partial)
type settings struct {
	InstallPath string `json:"installPath"`
	AppPath     string `json:"appPath"`
}

// envVarDenylist lists env-var keys that MUST NOT be set from shims.json
// config. These keys, if set from a user-controlled config file, can be
// used to hijack the spawned child process (LD_PRELOAD, DYLD_INSERT_LIBRARIES,
// BASH_ENV, ...) or break the shim system itself (PATH is managed by the
// shim system via .svc.rc + shims dir; allowing shims.json to override it
// would silently break PATH-scoped resolution). Denylist applies on all
// platforms — the Unix-only keys are no-ops on Windows.
var envVarDenylist = map[string]bool{
	"LD_PRELOAD":            true,
	"LD_LIBRARY_PATH":       true,
	"DYLD_LIBRARY_PATH":     true,
	"DYLD_INSERT_LIBRARIES": true,
	"IFS":                   true,
	"ENV":                   true,
	"BASH_ENV":              true,
	"PS1":                   true,
	"SHELLOPTS":             true,
	"PATH":                  true, // managed by the shim system itself
	// Interpreter / tool hooks that execute attacker-controlled code or
	// files when the target program starts (same hijack class as LD_PRELOAD
	// / BASH_ENV). PYTHONPATH/PERL5LIB/RUBYLIB steer module resolution to a
	// malicious module; *_OPT inject switches; GIT_SSH_COMMAND runs an
	// arbitrary command; BROWSER launches an arbitrary program.
	"NODE_OPTIONS":      true,
	"NPM_CONFIG_PREFIX": true,
	"GIT_SSH_COMMAND":   true,
	"GIT_EXEC_PATH":     true,
	"PYTHONSTARTUP":     true,
	"PYTHONPATH":        true,
	"PERL5LIB":          true,
	"PERL5OPT":          true,
	"RUBYLIB":           true,
	"RUBYOPT":           true,
	"CDPATH":            true,
	"BROWSER":           true,
}

// isDeniedEnvVar reports whether key is on the env-var denylist.
// Case-insensitive (Windows env keys are case-insensitive; on Unix the
// dangerous keys are conventionally uppercase, but we err on the side of
// rejecting any case variant).
func isDeniedEnvVar(key string) bool {
	return envVarDenylist[strings.ToUpper(key)]
}

// commandAliases maps a command to an alternate name to try when the real
// binary isn't found in the SDK's bin dirs. python3 -> python: Windows CPython
// ships python.exe but no python3.exe (python3 is a Unix convention); the
// shimmanager registers python3 as an alias of python, and this fallback
// resolves it to the real python binary so `python3` works on Windows.
var commandAliases = map[string]string{
	"python3": "python",
}

// Run executes the shim: looks up the real binary and execs it.
// This is called when the app binary is invoked via a hardlink named after a
// command, or via a .cmd/.bat wrapper that delegates to svc-shim.exe.
func Run() {
	// On Windows the binary is built with -H windowsgui (no console), so
	// stdio handles are invalid until we attach to the parent's console.
	// This must happen before any fmt.Fprintln(os.Stderr, ...) so shim
	// diagnostics are visible, and before execBinary so the spawned target
	// inherits valid handles.
	attachParentConsole()

	inv := parseInvocation()
	if inv.Command == "" {
		fmt.Fprintln(os.Stderr, "shim: cannot determine command name")
		os.Exit(1)
	}

	svcHome, err := resolveSvcHome()
	if err != nil {
		fmt.Fprintf(os.Stderr, "shim: cannot resolve SVC home: %v\n", err)
		os.Exit(1)
	}

	// `svc` itself: the console shim hardlink shimmanager installs on Windows.
	// Forward the whole invocation to the app binary (same argv, relayed
	// stdio, child's exit code) instead of looking it up in shims.json -- svc
	// is not an SDK command. execBinary never returns.
	if isSvcForward(inv.Command, runtime.GOOS) {
		appPath, err := resolveAppBinary()
		if err != nil {
			fmt.Fprintf(os.Stderr, "shim: %v\n", err)
			os.Exit(1)
		}
		execBinary(appPath, inv.Args)
		return
	}

	shimCfg, err := loadShimConfig(svcHome)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shim: cannot load shim config: %v\n", err)
		os.Exit(1)
	}

	sdkType, ok := lookupCommand(shimCfg.Commands, inv.Command)
	if !ok {
		fmt.Fprintf(os.Stderr, "shim: unknown command %q\n", inv.Command)
		os.Exit(1)
	}

	sdkCfg, ok := shimCfg.SdkTypes[sdkType]
	if !ok {
		fmt.Fprintf(os.Stderr, "shim: no config for SDK type %q\n", sdkType)
		os.Exit(1)
	}

	homeDir, _ := os.UserHomeDir()
	cwd, _ := os.Getwd()
	version, pinFile, err := resolveVersion(svcHome, sdkType, cwd, homeDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "shim: %v\n", err)
		os.Exit(1)
	}
	if version == "" {
		fmt.Fprintf(os.Stderr, "shim: no active version set for %s\n", sdkType)
		os.Exit(1)
	}

	versionDir := filepath.Join(svcHome, sdkType, version)
	// A project pin whose version is not installed is a hard error. Falling
	// back to the global version here would run a toolchain the project
	// explicitly did not ask for -- the one outcome a pin exists to prevent.
	if pinFile != "" {
		if info, statErr := os.Stat(versionDir); statErr != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "shim: %s\n", missingPinMessage(sdkType, version, pinFile))
			os.Exit(1)
		}
	}

	realBinary := resolveRealBinaryMulti(versionDir, sdkCfg.BinDirs, inv.Command)
	if realBinary == "" {
		// python3 -> python: Windows CPython ships python.exe but no python3.exe
		// (a Unix convention). The shimmanager registers python3 as an alias of
		// python; resolve it to the real python binary. Matches Unix where
		// python3 exists as a real executable/symlink.
		if alias, ok := lookupCommand(commandAliases, inv.Command); ok {
			realBinary = resolveRealBinaryMulti(versionDir, sdkCfg.BinDirs, alias)
		}
	}
	if realBinary == "" {
		fmt.Fprintf(os.Stderr, "shim: executable not found for %q under %s\n", inv.Command, versionDir)
		os.Exit(1)
	}

	// Set environment variables (JAVA_HOME, GOROOT, etc.)
	for key, relPath := range sdkCfg.EnvVars {
		if isDeniedEnvVar(key) {
			// O10: refuse to set denylisted env vars from shims.json —
			// they can hijack the child process (LD_PRELOAD, BASH_ENV, ...)
			// or break the shim system itself (PATH is shim-managed).
			fmt.Fprintf(os.Stderr, "shim: refusing to set denied env var %q from shims.json\n", key)
			continue
		}
		val := versionDir
		if relPath != "" {
			val = filepath.Join(versionDir, relPath)
		}
		os.Setenv(key, val)
	}

	execBinary(realBinary, inv.Args)
}

// isSvcForward reports whether the shim was invoked as the svc CLI itself
// (the svc.exe hardlink, or the legacy app name) rather than an SDK command.
// Windows names are case-insensitive. Pure for testability.
func isSvcForward(command, goos string) bool {
	if goos == "windows" {
		command = strings.ToLower(command)
	}
	return command == "svc" || command == "sdkversioncontrol"
}

// resolveAppBinary locates the app binary the svc console shim forwards to.
// settings.json (fixed <home>/.svc location, like resolveSvcHome) records it
// on every GUI launch and `svc init`; the NSIS default install dir is the
// fallback for installs where neither has run yet.
func resolveAppBinary() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	var s settings
	if data, err := os.ReadFile(filepath.Join(home, ".svc", "settings.json")); err == nil {
		if err := json.Unmarshal(data, &s); err != nil {
			fmt.Fprintf(os.Stderr, "svc shim: settings.json parse error: %v\n", err)
		}
	}
	for _, c := range appBinaryCandidates(s.AppPath, runtime.GOOS, os.Getenv) {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("cannot locate the SVC app binary; launch the app once or run 'svc init' so it records its path")
}

// appBinaryCandidates lists where the app binary may live, in trust order:
// the recorded path first, then the NSIS default ($ProgramFiles\SVC\svc.exe).
// Backslashes are built literally (not filepath.Join) so the list is identical
// on every host OS. Pure for testability.
func appBinaryCandidates(appPath, goos string, getenv func(string) string) []string {
	var out []string
	if appPath != "" {
		out = append(out, appPath)
	}
	if goos == "windows" {
		if pf := getenv("ProgramFiles"); pf != "" {
			out = append(out, pf+`\SVC\svc.exe`)
		}
	}
	return out
}

// lookupCommand looks up name in m. On Windows command names are
// case-insensitive (cmd.exe / batch are case-insensitive; a hardlink to
// NODE.exe is the same as node.exe), so the lookup is case-insensitive there.
// On Unix it is a direct (case-sensitive) map lookup. Returns the value and
// whether the key was found.
func lookupCommand(m map[string]string, name string) (string, bool) {
	if runtime.GOOS == "windows" {
		lower := strings.ToLower(name)
		for k, v := range m {
			if strings.ToLower(k) == lower {
				return v, true
			}
		}
		return "", false
	}
	v, ok := m[name]
	return v, ok
}

// resolveRealBinaryMulti finds the real executable for a command by trying
// each binDir (relative to versionDir) in order. First match wins. This
// supports SDKs that ship commands across multiple bin directories (e.g. Rust
// tarball has cargo/bin, rustc/bin, rustfmt-preview/bin).
func resolveRealBinaryMulti(versionDir string, binDirs []string, name string) string {
	for _, binDir := range binDirs {
		binPath := versionDir
		if binDir != "" {
			binPath = filepath.Join(versionDir, binDir)
		}
		if p := resolveRealBinary(binPath, name); p != "" {
			return p
		}
	}
	return ""
}

// resolveRealBinary finds the real executable for a command name in binPath.
// On Unix: returns <binPath>/<name>. On Windows: tries .exe, .cmd, .bat in
// order and returns the first existing match (commands may ship as any of
// these depending on the SDK, e.g. npm.cmd, gradle.bat).
func resolveRealBinary(binPath, name string) string {
	if runtime.GOOS == "windows" {
		for _, ext := range []string{".exe", ".cmd", ".bat"} {
			candidate := filepath.Join(binPath, name+ext)
			if _, err := os.Stat(candidate); err == nil {
				return candidate
			}
		}
		return ""
	}
	candidate := filepath.Join(binPath, name)
	if _, err := os.Stat(candidate); err == nil {
		return candidate
	}
	return ""
}

// resolveSvcHome finds the .svc directory.
// It reads settings.json for a custom install path, falling back to ~/.svc.
func resolveSvcHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	defaultDir := filepath.Join(home, ".svc")

	// Try reading settings.json for a custom install path
	settingsPath := filepath.Join(defaultDir, "settings.json")
	data, err := os.ReadFile(settingsPath)
	if err != nil {
		// File not found is normal for first-time users — silent.
		return defaultDir, nil
	}
	var s settings
	if err := json.Unmarshal(data, &s); err != nil {
		// L6: Parse error is abnormal — log so users with custom InstallPath know why.
		fmt.Fprintf(os.Stderr, "svc shim: settings.json parse error: %v, using default %s\n", err, defaultDir)
		return defaultDir, nil
	}
	if s.InstallPath != "" {
		dir := s.InstallPath
		if !filepath.IsAbs(dir) {
			if abs, err := filepath.Abs(dir); err == nil {
				dir = abs
			}
		}
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, nil
		}
		// L14: an installPath that does not exist (or is not a directory)
		// must not be used blindly — every later read (shims.json,
		// config.json) would fail with confusing errors. Fall back to the
		// default and tell the user why their custom path was ignored.
		fmt.Fprintf(os.Stderr, "svc shim: settings.json installPath %q is not a usable directory, using default %s\n", s.InstallPath, defaultDir)
	}
	return defaultDir, nil
}

// isValidStdHandle reports whether a raw GetStdHandle result is a usable
// handle. GetStdHandle signals "no handle" with 0 or INVALID_HANDLE_VALUE
// (-1); the latter surfaces as an all-ones uintptr on both 32-bit and
// 64-bit, and defensively we also reject a zero-extended 32-bit -1 on
// 64-bit systems. Passing such a value to os.NewFile would hand the shim a
// file whose every read/write fails (os.NewFile(-1)).
func isValidStdHandle(r uintptr) bool {
	if r == 0 || r == ^uintptr(0) {
		return false
	}
	if r == uintptr(uint32(0xFFFFFFFF)) {
		return false
	}
	return true
}

func loadShimConfig(svcHome string) (*ShimConfig, error) {
	path := filepath.Join(svcHome, "shims.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg ShimConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// resolveVersion picks the version one shim invocation should run: the
// project pin when the working directory is governed by a .svc.toml that pins
// sdkType, the globally active version otherwise. pinFile is the .svc.toml
// that pinned it, empty when the answer is the global one.
//
// A malformed .svc.toml is an error rather than a reason to fall back: the
// project asked for a specific version and running a different one silently
// is worse than refusing to run.
func resolveVersion(svcHome, sdkType, cwd, homeDir string) (version, pinFile string, err error) {
	global, err := loadActiveVersion(svcHome, sdkType)
	if err != nil {
		return "", "", fmt.Errorf("cannot load active version: %w", err)
	}
	pinned, file, err := project.Lookup(cwd, homeDir, sdkType)
	if err != nil {
		return "", file, err
	}
	if pinned != "" {
		return pinned, file, nil
	}
	return global, "", nil
}

// missingPinMessage is the refusal printed when a project pins a version that
// is not installed, with the exact command that installs it.
func missingPinMessage(sdkType, version, pinFile string) string {
	return fmt.Sprintf("%s %s is pinned by %s but is not installed. Run: svc install %s %s",
		sdkType, version, pinFile, sdkType, version)
}

func loadActiveVersion(svcHome string, sdkType string) (string, error) {
	path := filepath.Join(svcHome, "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var cfg svcConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return "", err
	}
	return cfg.ActiveVersions[sdkType], nil
}
