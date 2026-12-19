package helpers

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSystemDirsIsCrossPlatform walks every platform's answer out of the pure
// function, so the Windows directories are pinned on a Unix host and vice
// versa. What matters is that the list is absolute and OS-guaranteed: these
// are the directories a wrapper script inside an SDK reaches for when the
// scoped PATH has nothing else in it.
func TestSystemDirsIsCrossPlatform(t *testing.T) {
	tests := []struct {
		name       string
		goos       string
		systemRoot string
		want       []string
	}{
		{
			name: "linux",
			goos: "linux",
			want: []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"},
		},
		{
			name: "darwin",
			goos: "darwin",
			want: []string{"/usr/bin", "/bin", "/usr/sbin", "/sbin"},
		},
		{
			name:       "windows expands SystemRoot",
			goos:       "windows",
			systemRoot: `D:\WinDir`,
			want:       []string{`D:\WinDir\System32`, `D:\WinDir`, `D:\WinDir\System32\Wbem`},
		},
		{
			name:       "windows tolerates a trailing separator",
			goos:       "windows",
			systemRoot: `D:\WinDir\`,
			want:       []string{`D:\WinDir\System32`, `D:\WinDir`, `D:\WinDir\System32\Wbem`},
		},
		{
			name: "windows falls back to the install default",
			goos: "windows",
			want: []string{`C:\Windows\System32`, `C:\Windows`, `C:\Windows\System32\Wbem`},
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got := systemDirs(testCase.goos, testCase.systemRoot)
			if strings.Join(got, "|") != strings.Join(testCase.want, "|") {
				t.Errorf("systemDirs(%q, %q) = %v, want %v",
					testCase.goos, testCase.systemRoot, got, testCase.want)
			}
			// filepath.IsAbs is host-relative, so the check spells out what
			// absolute means for each family instead of asking the host.
			for _, dir := range got {
				absolute := strings.HasPrefix(dir, "/") || strings.Contains(dir, `:\`)
				if !absolute {
					t.Errorf("systemDirs(%q, ...) returned the relative directory %q", testCase.goos, dir)
				}
			}
		})
	}
}

// TestWithSystemPathKeepsTheScopeInFront is the precedence contract: the SDK's
// own directories must stay ahead of the system ones, or a scoped probe could
// answer with a system copy of the command it was asked about.
func TestWithSystemPathKeepsTheScopeInFront(t *testing.T) {
	scoped := filepath.Join(t.TempDir(), "python", "bin")
	got := WithSystemPath(scoped)
	sep := string(os.PathListSeparator)
	if !strings.HasPrefix(got, scoped+sep) {
		t.Fatalf("WithSystemPath(%q) = %q; the scoped directory must come first", scoped, got)
	}
	if len(strings.Split(got, sep)) < 2 {
		t.Fatalf("WithSystemPath(%q) = %q; want the system directories appended", scoped, got)
	}
	for _, dir := range systemDirs(runtime.GOOS, os.Getenv("SystemRoot")) {
		if !strings.Contains(got, dir) {
			t.Errorf("WithSystemPath(%q) = %q; missing the system directory %q", scoped, got, dir)
		}
	}
}

// TestWithSystemPathLeavesAnEmptyScopeAlone pins the "no active version"
// answer: an empty scoped PATH means there was nothing to scope to, and
// quietly widening it into a full system PATH would change what a caller with
// no SDK installed sees.
func TestWithSystemPathLeavesAnEmptyScopeAlone(t *testing.T) {
	if got := WithSystemPath(""); got != "" {
		t.Errorf(`WithSystemPath("") = %q, want ""`, got)
	}
}
