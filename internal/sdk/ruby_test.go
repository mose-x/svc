package sdk

import (
	"strings"
	"testing"
)

// rubyWindowsSpec is the Windows override the registry carries for Ruby
// (RubyInstaller2). The asset-picking rules below are the ones the deleted
// concrete picker enforced; they now live in the generic backend.
func rubyWindowsSpec(t *testing.T) BackendSpec {
	t.Helper()
	def, ok := DefaultCatalog().Definition(Ruby)
	if !ok {
		t.Fatal("ruby missing from the registry")
	}
	ov, ok := def.Backend.Overrides["windows"]
	if !ok {
		t.Fatal("ruby has no windows override")
	}
	return ov
}

// TestRubyInstallerAssetSkipsSignatureSidecar verifies the x64 archive picker
// does NOT select ".7z.asc" signature files. A substring match ("-x64.7z"
// anywhere) hit the sidecar first when it was listed before the real archive;
// only a suffix match is correct.
func TestRubyInstallerAssetSkipsSignatureSidecar(t *testing.T) {
	f := &genericFetcher{}
	assets := []githubAsset{
		{Name: "rubyinstaller-3.2.2-1-x64.7z.asc", BrowserDownloadURL: "https://github.com/x/y.asc"},
		{Name: "rubyinstaller-3.2.2-1-x64.7z", BrowserDownloadURL: "https://github.com/x/y.7z"},
	}
	url, name, ok := f.pickGithubAsset(rubyWindowsSpec(t), "3.2.2", assets, "windows", "amd64")
	if !ok || name != "rubyinstaller-3.2.2-1-x64.7z" {
		t.Errorf("picked %q; want the real 7z archive, not the .asc sidecar", name)
	}
	if !strings.HasSuffix(url, "y.7z") {
		t.Errorf("URL should point at the archive, got %q", url)
	}
}

// TestRubyInstallerAssetIgnoresJavadoc keeps the long-standing exclusion of
// the -javadoc archive intact via the suffix rule.
func TestRubyInstallerAssetIgnoresJavadoc(t *testing.T) {
	f := &genericFetcher{}
	assets := []githubAsset{
		{Name: "rubyinstaller-3.2.2-1-x64-javadoc.7z", BrowserDownloadURL: "https://github.com/x/javadoc.7z"},
		{Name: "rubyinstaller-3.2.2-1-x64.7z", BrowserDownloadURL: "https://github.com/x/y.7z"},
	}
	_, name, _ := f.pickGithubAsset(rubyWindowsSpec(t), "3.2.2", assets, "windows", "amd64")
	if name != "rubyinstaller-3.2.2-1-x64.7z" {
		t.Errorf("picked %q; want the main archive, not javadoc", name)
	}
}

// TestRubyInstallerAssetFallback exercises the constructed-URL fallback when a
// release lists no matching asset at all.
func TestRubyInstallerAssetFallback(t *testing.T) {
	f := &genericFetcher{}
	assets := []githubAsset{
		{Name: "rubyinstaller-3.2.2-1-x64.7z.asc", BrowserDownloadURL: "https://github.com/x/y.asc"},
	}
	url, name, ok := f.pickGithubAsset(rubyWindowsSpec(t), "3.2.2", assets, "windows", "amd64")
	if !ok || name != "rubyinstaller-3.2.2-1-x64.7z" {
		t.Errorf("fallback fileName = %q; want rubyinstaller-3.2.2-1-x64.7z", name)
	}
	if !strings.Contains(url, "RubyInstaller-3.2.2-1") || !strings.HasSuffix(url, name) {
		t.Errorf("fallback URL malformed: %q", url)
	}
}

// TestRubyUnixPrefersYjit pins the priority-suffix rule: the YJIT build wins
// when both exist, and the no_yjit build is used when it is the only one.
func TestRubyUnixPrefersYjit(t *testing.T) {
	def, _ := DefaultCatalog().Definition(Ruby)
	f := &genericFetcher{}
	both := []githubAsset{
		{Name: "ruby-3.3.0.x86_64_linux.no_yjit.tar.gz", BrowserDownloadURL: "https://x/noyjit"},
		{Name: "ruby-3.3.0.x86_64_linux.tar.gz", BrowserDownloadURL: "https://x/yjit"},
	}
	_, name, ok := f.pickGithubAsset(def.Backend, "3.3.0", both, "linux", "amd64")
	if !ok || name != "ruby-3.3.0.x86_64_linux.tar.gz" {
		t.Errorf("picked %q; want the YJIT build", name)
	}
	only := []githubAsset{both[0]}
	_, name, ok = f.pickGithubAsset(def.Backend, "3.3.0", only, "linux", "amd64")
	if !ok || name != "ruby-3.3.0.x86_64_linux.no_yjit.tar.gz" {
		t.Errorf("picked %q; want the no_yjit fallback", name)
	}
}
