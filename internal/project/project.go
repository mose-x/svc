// Package project implements project-scoped SDK version pins.
//
// A repository opts in by checking in a `.svc.toml` file at its root:
//
//	nodejs = "20.11.0"
//	go = "1.25.5"
//
// The file is a deliberately tiny subset of TOML: one `key = "value"` per
// line, `#` comments, blank lines. Keys are SDK identifiers (what `svc list`
// prints in its first column) and values are exact, already-installed
// versions. Nothing else is accepted: an unknown SDK, a malformed line or a
// duplicate key is an error rather than something to guess about, because the
// shim reads this file on every command and running the wrong toolchain is
// worse than refusing to run one.
//
// The nearest `.svc.toml` wins, found by walking up from the working
// directory and stopping at the enclosing git root. The home directory is
// never a project: a `.svc.toml` dropped in $HOME would silently pin every
// terminal on the machine.
package project

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"svc/internal/helpers"
	"svc/internal/sdk"
)

// FileName is the file a project checks in to pin SDK versions.
const FileName = ".svc.toml"

// RegistryFile is the file under the SVC dir that lists the projects the GUI
// shows. It holds paths and nothing else: the pins stay in each project's own
// .svc.toml, which is the single source of truth, so there is no second copy
// to drift and no sync step to get wrong.
const RegistryFile = "projects.json"

// maxFileSize bounds what Parse will look at. The file is a handful of lines;
// anything larger is a mistake (a lockfile pasted into it, a binary), and
// reading it whole on every shim invocation is exactly what an unbounded read
// must not do.
const maxFileSize = 64 << 10

// The values Resolution.Source reports.
const (
	// SourceProject means the project's .svc.toml pins this SDK.
	SourceProject = "project"
	// SourceGlobal means no pin, so the global active version applies.
	SourceGlobal = "global"
	// SourceNone means neither the project nor the global config sets a
	// version for this SDK.
	SourceNone = "none"
)

// Parse validates and parses the contents of a .svc.toml. An empty file is
// valid and pins nothing: an empty pin list falls back to the global config
// exactly like an absent file.
func Parse(data []byte) (map[string]string, error) {
	if len(data) > maxFileSize {
		return nil, fmt.Errorf("the file is larger than %d bytes", maxFileSize)
	}
	pins := make(map[string]string)
	catalog := sdk.DefaultCatalog()
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, err := parsePinLine(line)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		if _, ok := catalog.Definition(sdk.SdkType(key)); !ok {
			return nil, fmt.Errorf("line %d: unknown SDK %q", i+1, key)
		}
		if err := validateVersion(value); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		if _, dup := pins[key]; dup {
			return nil, fmt.Errorf("line %d: %s is pinned twice", i+1, key)
		}
		pins[key] = value
	}
	return pins, nil
}

// parsePinLine splits one `sdk = "version"` line. A trailing `# comment` is
// allowed after the closing quote; everything else after it is not.
func parsePinLine(line string) (key, value string, err error) {
	eq := strings.IndexByte(line, '=')
	if eq < 0 {
		return "", "", fmt.Errorf("expected `sdk = \"version\"`, got %q", line)
	}
	key = strings.TrimSpace(line[:eq])
	if !isSdkKey(key) {
		return "", "", fmt.Errorf("invalid SDK identifier %q", key)
	}
	rest := strings.TrimSpace(line[eq+1:])
	if len(rest) < 2 || rest[0] != '"' {
		return "", "", fmt.Errorf("the version of %s must be a double-quoted string", key)
	}
	end := strings.IndexByte(rest[1:], '"')
	if end < 0 {
		return "", "", fmt.Errorf("unterminated string for %s", key)
	}
	value = rest[1 : end+1]
	if tail := strings.TrimSpace(rest[end+2:]); tail != "" && !strings.HasPrefix(tail, "#") {
		return "", "", fmt.Errorf("unexpected text after the value of %s: %q", key, tail)
	}
	return key, value, nil
}

// isSdkKey reports whether s is shaped like a registry identifier.
func isSdkKey(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// validateVersion applies the same path-segment rule the installer and the
// storage layer apply to a version directory name, plus a whitespace refusal:
// the value becomes a directory name under the SVC home and the shim joins it
// onto a path.
func validateVersion(version string) error {
	if version == "" {
		return errors.New("the version cannot be empty")
	}
	if strings.ContainsAny(version, " \t") {
		return fmt.Errorf("invalid version %q", version)
	}
	return helpers.ValidatePathSegment(version)
}

// Read loads one .svc.toml. A missing file is reported as an error for which
// os.IsNotExist is true, exactly like os.ReadFile.
func Read(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	pins, err := Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return pins, nil
}

// Discover returns the path of the nearest .svc.toml that governs dir, or ""
// when no directory between dir and the enclosing git root pins anything.
//
// The walk stops after the directory holding .git (that directory is still
// searched: the pin file belongs at the repository root), at the filesystem
// root, and before homeDir -- a .svc.toml in $HOME governs nothing.
func Discover(dir, homeDir string) string {
	for _, d := range ancestorDirs(dir, homeDir) {
		candidate := filepath.Join(d, FileName)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() {
			return candidate
		}
	}
	return ""
}

// ancestorDirs lists the directories a project lookup may consult, nearest
// first. It stops after the enclosing git root and never includes homeDir.
func ancestorDirs(dir, homeDir string) []string {
	if dir == "" {
		return nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	cur := filepath.Clean(abs)
	home := ""
	if homeDir != "" {
		if h, err := filepath.Abs(homeDir); err == nil {
			home = filepath.Clean(h)
		}
	}
	var dirs []string
	for {
		if home != "" && cur == home {
			break
		}
		dirs = append(dirs, cur)
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return dirs
}

// Lookup returns the version sdkID is pinned to for dir, and the file that
// pins it. It returns ("", "", nil) when no .svc.toml governs dir or the one
// that does pins a different SDK. An unreadable or malformed file is an
// error: the shim must refuse to run rather than quietly falling back to the
// global version in a project that asked for a specific one.
func Lookup(dir, homeDir, sdkID string) (version, file string, err error) {
	file = Discover(dir, homeDir)
	if file == "" {
		return "", "", nil
	}
	pins, err := Read(file)
	if err != nil {
		return "", file, err
	}
	return pins[sdkID], file, nil
}

// SetPin writes sdkID = "version" into the .svc.toml at path, creating the
// file when it does not exist.
//
// The file is re-read at write time and only that one key's line is replaced
// (or appended), so an edit made by hand after the caller last looked is
// preserved rather than overwritten. The new content is validated before it is
// written, and the write is a temp file in the same directory renamed over the
// target: the shim reads this file on every command, and it must see either
// the old file or the new one, never half of one.
func SetPin(path, sdkID, version string) error {
	if _, ok := sdk.DefaultCatalog().Definition(sdk.SdkType(sdkID)); !ok {
		return fmt.Errorf("unknown SDK %q", sdkID)
	}
	if err := validateVersion(version); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err == nil {
		if _, perr := Parse(data); perr != nil {
			return fmt.Errorf("%s: %w", path, perr)
		}
	}
	lines := splitLines(string(data))
	entry := fmt.Sprintf("%s = %q", sdkID, version)
	replaced := false
	for i, line := range lines {
		if key, ok := lineKey(line); ok && key == sdkID {
			lines[i] = entry
			replaced = true
		}
	}
	if !replaced {
		lines = append(lines, entry)
	}
	return writePinFile(path, lines)
}

// UnsetPin removes sdkID's line from the .svc.toml at path, leaving every
// other line -- comments included -- as it was. It reports whether a line was
// actually removed; a missing file or an absent key is (false, nil), because
// the caller's goal (the SDK is not pinned here) already holds.
func UnsetPin(path, sdkID string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if _, perr := Parse(data); perr != nil {
		return false, fmt.Errorf("%s: %w", path, perr)
	}
	lines := splitLines(string(data))
	kept := make([]string, 0, len(lines))
	removed := false
	for _, line := range lines {
		if key, ok := lineKey(line); ok && key == sdkID {
			removed = true
			continue
		}
		kept = append(kept, line)
	}
	if !removed {
		return false, nil
	}
	return true, writePinFile(path, kept)
}

// splitLines splits a file into lines without the trailing empty element a
// final newline would produce, so a caller can join the slice back with "\n"
// and add one terminator.
func splitLines(content string) []string {
	if content == "" {
		return nil
	}
	content = strings.TrimSuffix(content, "\n")
	return strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
}

// lineKey reports the key a `key = value` line declares. Comments, blank
// lines and lines without an equal sign declare nothing.
func lineKey(line string) (string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", false
	}
	eq := strings.IndexByte(trimmed, '=')
	if eq < 0 {
		return "", false
	}
	key := strings.TrimSpace(trimmed[:eq])
	if key == "" {
		return "", false
	}
	return key, true
}

// writePinFile validates the edited lines and writes them atomically.
func writePinFile(path string, lines []string) error {
	content := ""
	if len(lines) > 0 {
		content = strings.Join(lines, "\n") + "\n"
	}
	if _, err := Parse([]byte(content)); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return writeAtomic(path, []byte(content))
}

// writeAtomic writes data to a temp file in path's directory and renames it
// over path, so a concurrent reader (the shim runs on every command) sees the
// old file or the new one and never a truncated one.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// FormatPins renders a pin map as one stable, sorted line: `go=1.25.5,
// nodejs=20.11.0`. It is the text both shells use wherever a pin list is
// shown on one line, so the order never depends on map iteration.
func FormatPins(pins map[string]string) string {
	if len(pins) == 0 {
		return ""
	}
	keys := make([]string, 0, len(pins))
	for key := range pins {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+pins[key])
	}
	return strings.Join(parts, ", ")
}
