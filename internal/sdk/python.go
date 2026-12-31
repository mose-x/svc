package sdk

import (
	"path/filepath"
	"runtime"
	"strings"
)

// IsSystemPythonPath reports whether binPath points at a system-managed Python
// binary that cannot be safely imported. Importing such a copy would CopyDir
// an OS directory (e.g. /usr or C:\Windows) into the app's managed store, so
// the app should refuse and guide the user to install via the app instead.
// Covered cases:
//   - macOS /usr/bin/python3 (SSV-protected, also CLT framework path)
//   - Linux /usr/bin/python3 (distro package, owned by package manager)
//   - Windows Microsoft Store python.exe stub (WindowsApps alias)
func IsSystemPythonPath(binPath string) bool {
	return isSystemPythonPath(runtime.GOOS, binPath)
}

// isSystemPythonPath is the pure core (goos parameter) so tests can exercise
// all platforms on any host.
func isSystemPythonPath(goos, binPath string) bool {
	if binPath == "" {
		return false
	}
	// ReplaceAll (not just filepath.ToSlash) so Windows backslash paths are
	// normalized on non-Windows test hosts too.
	p := strings.ReplaceAll(filepath.ToSlash(binPath), "\\", "/")
	lower := strings.ToLower(p)
	switch goos {
	case "darwin":
		// H7: prefixes are lowercase; match against the lowercased path so
		// /System/ and /Library/ (capitalized on macOS) are caught.
		for _, prefix := range []string{"/usr/bin/", "/bin/", "/sbin/", "/system/", "/library/"} {
			if strings.HasPrefix(lower, prefix) {
				return true
			}
		}
	case "linux":
		for _, prefix := range []string{"/usr/bin/", "/bin/", "/sbin/", "/usr/lib/"} {
			if strings.HasPrefix(lower, prefix) {
				return true
			}
		}
	case "windows":
		if strings.HasPrefix(lower, "c:/windows/system32/") ||
			strings.HasPrefix(lower, "c:/windows/syswow64/") {
			return true
		}
		// Microsoft Store alias stub (e.g. %LOCALAPPDATA%\Microsoft\WindowsApps\python.exe)
		if strings.Contains(lower, "windowsapps") {
			return true
		}
	}
	return false
}

// IsWindowsStorePython reports whether binPath is a Microsoft Store Python
// alias stub (e.g. %LOCALAPPDATA%\Microsoft\WindowsApps\python.exe). The stub
// is not a real interpreter: executing it opens the Microsoft Store, so the
// app must skip detection entirely -- no version probe, no import offer, and
// no entry shown in the SDK list. Pure path check (no GOOS gate) so tests can
// exercise it on any host; callers only invoke it on Windows.
func IsWindowsStorePython(binPath string) bool {
	if binPath == "" {
		return false
	}
	lower := normalizePathForMatch(binPath)
	return strings.Contains(lower, "appdata/local/microsoft/windowsapps")
}
