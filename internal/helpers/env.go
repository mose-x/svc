package helpers

import (
	"os"
	"runtime"
	"strings"
)

// ReplacePathEnv returns a new env slice derived from env with any existing
// PATH entry removed (case-insensitive on Windows where env keys are
// case-insensitive, exact match on Unix) and the given newPath appended.
// Used everywhere we need to override PATH for a spawned SDK command —
// previously the code did `append(os.Environ(), "PATH="+...)` which left the
// parent process's PATH in front of the new value, and on Windows the spawn
// inherited both (ambiguous; cmd.exe uses the FIRST match).
func ReplacePathEnv(env []string, newPath string) []string {
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		key, _, _ := splitEnvVar(kv)
		if strings.EqualFold(key, "PATH") {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "PATH="+newPath)
}

// WithSystemPath returns scopedPath with the OS's own executable directories
// appended after it, so a command resolved inside an SDK can still reach the
// system utilities its wrapper scripts call. Python's pip launcher is a
// /bin/sh script that runs realpath and dirname to find its own interpreter:
// with nothing but the SDK's bin directory on PATH both are missing, the probe
// dies with exit 126, and the caller reads that as "pip is not installed".
//
// The scoped directories stay in front, so the SDK's own binaries still win
// over any system copy of the same name, and the appended list is the OS
// default rather than the user's PATH on purpose: a service launched from
// Finder inherits exactly that default, so a probe must not depend on what
// the user's shell rc happens to add. An empty scopedPath (no active version
// to scope to) is returned unchanged.
func WithSystemPath(scopedPath string) string {
	if scopedPath == "" {
		return scopedPath
	}
	dirs := systemDirs(runtime.GOOS, os.Getenv("SystemRoot"))
	if len(dirs) == 0 {
		return scopedPath
	}
	sep := string(os.PathListSeparator)
	return scopedPath + sep + strings.Join(dirs, sep)
}

// systemDirs lists the directories the operating system itself guarantees, for
// goos, expanding the Windows system root from systemRoot ("" falls back to
// the install default). The paths are built by string rather than by
// filepath.Join so the Windows answer stays a Windows path when the tests run
// it on any other host.
func systemDirs(goos, systemRoot string) []string {
	if goos != "windows" {
		return []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"}
	}
	root := strings.TrimSuffix(systemRoot, `\`)
	if root == "" {
		root = `C:\Windows`
	}
	return []string{root + `\System32`, root, root + `\System32\Wbem`}
}

// splitEnvVar splits an env entry "KEY=VALUE" into key and value. Returns empty
// key for entries without '='. Pure logic — safe to unit-test cross-platform.
func splitEnvVar(kv string) (key, value string, hasEq bool) {
	for i := 0; i < len(kv); i++ {
		if kv[i] == '=' {
			return kv[:i], kv[i+1:], true
		}
	}
	return "", kv, false
}
