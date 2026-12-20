//go:build !windows

package pathmgr

import "testing"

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
