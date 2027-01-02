//go:build !windows

package pathmgr

import (
	"reflect"
	"strings"
	"testing"
)

// TestEnvAssignsKey pins the exact-key conflict match: prefix-sharing names
// (GOROOT_1_25_X64 on CI runners) and mentions inside other values are not
// assignments of the key.
func TestEnvAssignsKey(t *testing.T) {
	for _, tc := range []struct {
		line string
		want bool
	}{
		{"GOROOT=/opt/go", true},
		{"export GOROOT=/opt/go", true},
		{"  GOROOT = /opt/go", true},
		{"GOROOT_1_25_X64=/opt/hostedtoolcache/go/1.25.14/x64", false},
		{`export PATH="$GOROOT/bin:$PATH"`, false},
		{"# GOROOT=/opt/go", false},
		{"GOROOT", false},
	} {
		if got := envAssignsKey(tc.line, "GOROOT"); got != tc.want {
			t.Errorf("envAssignsKey(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}

// TestScanSystemConfigContentDedupesRepeats pins the rule that one source
// entry is reported once. Fedora's /etc/profile pathmunges /usr/sbin on both
// the root and the non-root branch and /usr/sbin carries the distro's python3,
// so doctor used to print "profile: /usr/sbin, profile: /usr/sbin" -- one
// conflict, listed twice.
func TestScanSystemConfigContentDedupesRepeats(t *testing.T) {
	const sdkDir = "/opt/svc/go"
	content := strings.Join([]string{
		`if [ "$EUID" = "0" ]; then`,
		`    pathmunge /opt/svc/go/bin`,
		`else`,
		`    pathmunge /opt/svc/go/bin after`,
		`fi`,
		`export GOROOT=/opt/go`,
		`export GOROOT=/opt/go`,
	}, "\n")
	got := scanSystemConfigContent("/etc/profile", content, sdkDir, "go", []string{"GOROOT"})
	want := []string{"profile: /opt/svc/go/bin", "profile: export GOROOT=/opt/go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scanSystemConfigContent dedupe = %q, want %q", got, want)
	}
}

// TestScanSystemConfigContentKeepsDistinctEntries is the other half: dedupe
// must not swallow a genuinely different directory or a different env key.
func TestScanSystemConfigContentKeepsDistinctEntries(t *testing.T) {
	const sdkDir = "/opt/svc/go"
	content := strings.Join([]string{
		`pathmunge /opt/svc/go/bin`,
		`pathmunge /opt/svc/go-alt/bin`,
		`export GOROOT=/opt/go`,
		`export GOROOT_EXTRA=/opt/go`,
	}, "\n")
	got := scanSystemConfigContent("/etc/profile", content, sdkDir, "go", []string{"GOROOT"})
	want := []string{"profile: /opt/svc/go/bin", "profile: /opt/svc/go-alt/bin", "profile: export GOROOT=/opt/go"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("scanSystemConfigContent = %q, want %q", got, want)
	}
}
