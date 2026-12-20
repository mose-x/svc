package pathmgr

import (
	"os"
	"path/filepath"
	"testing"
)

// TestDetectSdkRootDescendsArchiveWrappers pins the import fix: vendor
// tarballs wrap the SDK root in one top-level directory (go1.27.tar.gz ->
// go/), and DetectSdkRoot used to validate only the extraction dir itself,
// returning "" for go and failing every wrapped archive import.
func TestDetectSdkRootDescendsArchiveWrappers(t *testing.T) {
	mkdir := func(parts ...string) string {
		t.Helper()
		dir := filepath.Join(append([]string{t.TempDir()}, parts...)...)
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	touch := func(dir, name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0755); err != nil {
			t.Fatal(err)
		}
	}

	// go: wrapper dir holds bin/
	wrap := mkdir("go", "bin")
	touch(wrap, "go")
	if got := DetectSdkRoot(filepath.Dir(wrap), "go"); got != filepath.Dir(wrap) {
		t.Errorf("wrapped go root = %q, want %q", got, filepath.Dir(wrap))
	}
	// go: flat layout still works
	flat := mkdir("bin")
	touch(flat, "go")
	if got := DetectSdkRoot(flat, "go"); got != filepath.Dir(flat) {
		t.Errorf("flat go root = %q, want %q", got, filepath.Dir(flat))
	}
	// jdk wrapper
	jwrap := mkdir("jdk-17.0.2")
	touch(jwrap, "release")
	if got := DetectSdkRoot(filepath.Dir(jwrap), "jdk"); got != jwrap {
		t.Errorf("wrapped jdk root = %q, want %q", got, jwrap)
	}
	// nodejs wrapper with bin/node
	nwrap := mkdir("node-v22.0.0", "bin")
	touch(nwrap, "node")
	if got := DetectSdkRoot(filepath.Dir(nwrap), "nodejs"); got != filepath.Dir(nwrap) {
		t.Errorf("wrapped nodejs root = %q, want %q", got, filepath.Dir(nwrap))
	}
	// validation still rejects a wrong tree
	empty := t.TempDir()
	if got := DetectSdkRoot(empty, "go"); got != "" {
		t.Errorf("empty dir go root = %q, want empty", got)
	}
	// no-rule types keep the plain candidate
	if got := DetectSdkRoot(empty, "python"); got != empty {
		t.Errorf("no-rule root = %q, want %q", got, empty)
	}
	// bin suffix still stripped before validation
	if got := DetectSdkRoot(wrap, "go"); got != filepath.Dir(wrap) {
		t.Errorf("bin-suffixed go root = %q, want %q", got, filepath.Dir(wrap))
	}
}
