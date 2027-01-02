package sdk

import (
	"strings"
	"testing"
)

// The SDKs added in the first "data-only" batch (uv, bun, deno, gh, cmake,
// helm, kustomize, just, nushell, duckdb, k9s, buf, opentofu) ship no Go
// fetcher: everything about how their releases are turned into download URLs
// is in registry.json. These tests pin that data against the asset lists of
// the real releases (names copied from the GitHub releases API, 2027-01-02),
// including the decoy assets each release also carries.

type newSdkAssetCase struct {
	sdk    SdkType
	ver    string
	assets []string
	// want maps "goos/goarch" to the asset name pickGithubAsset must select.
	want map[string]string
}

var newSdkAssetCases = []newSdkAssetCase{
	{
		sdk: UV, ver: "0.14.0",
		assets: []string{
			"uv-aarch64-apple-darwin.tar.gz", "uv-x86_64-apple-darwin.tar.gz",
			"uv-aarch64-unknown-linux-gnu.tar.gz", "uv-x86_64-unknown-linux-gnu.tar.gz",
			"uv-aarch64-unknown-linux-musl.tar.gz", "uv-aarch64-unknown-linux-musl.tar.gz.sha256",
			"uv-arm-unknown-linux-musleabihf.tar.gz", "uv-i686-unknown-linux-gnu.tar.gz",
			"uv-aarch64-pc-windows-msvc.zip", "uv-x86_64-pc-windows-msvc.zip",
			"uv-i686-pc-windows-msvc.zip", "uv-installer.sh", "uv-installer.ps1",
			"uv-aarch64-apple-darwin.tar.gz.sha256", "dist-manifest.json", "sha256.sum", "source.tar.gz",
		},
		want: map[string]string{
			"linux/amd64":   "uv-x86_64-unknown-linux-gnu.tar.gz",
			"linux/arm64":   "uv-aarch64-unknown-linux-gnu.tar.gz",
			"darwin/amd64":  "uv-x86_64-apple-darwin.tar.gz",
			"darwin/arm64":  "uv-aarch64-apple-darwin.tar.gz",
			"windows/amd64": "uv-x86_64-pc-windows-msvc.zip",
			"windows/arm64": "uv-aarch64-pc-windows-msvc.zip",
		},
	},
	{
		sdk: Bun, ver: "1.5.0",
		assets: []string{
			"bun-darwin-aarch64.zip", "bun-darwin-x64.zip",
			"bun-darwin-aarch64-profile.zip", "bun-darwin-x64-baseline.zip", "bun-darwin-x64-profile.zip",
			"bun-linux-aarch64.zip", "bun-linux-x64.zip", "bun-linux-x64-baseline.zip", "bun-linux-x64-musl.zip",
			"bun-linux-aarch64-musl.zip", "bun-linux-x64-android.zip",
			"bun-windows-aarch64.zip", "bun-windows-x64.zip", "bun-windows-x64-baseline.zip",
			"bun-windows-aarch64-profile.zip", "bun-freebsd-x64.zip", "SHASUMS256.txt",
		},
		want: map[string]string{
			"linux/amd64":   "bun-linux-x64.zip",
			"linux/arm64":   "bun-linux-aarch64.zip",
			"darwin/amd64":  "bun-darwin-x64.zip",
			"darwin/arm64":  "bun-darwin-aarch64.zip",
			"windows/amd64": "bun-windows-x64.zip",
			"windows/arm64": "bun-windows-aarch64.zip",
		},
	},
	{
		// denort-* shares the "-<target>.zip" ending, so the spec's suffix is
		// the full "deno-<target>.zip" name.
		sdk: Deno, ver: "2.9.10",
		assets: []string{
			"deno-aarch64-apple-darwin.zip", "deno-x86_64-apple-darwin.zip",
			"deno-aarch64-unknown-linux-gnu.zip", "deno-x86_64-unknown-linux-gnu.zip",
			"deno-aarch64-pc-windows-msvc.zip", "deno-x86_64-pc-windows-msvc.zip",
			"denort-aarch64-apple-darwin.zip", "denort-x86_64-unknown-linux-gnu.zip",
			"denort-aarch64-pc-windows-msvc.zip",
			"deno-aarch64-apple-darwin.zip.sha256sum", "deno-aarch64-apple-darwin.sha256sum",
			"deno-aarch64-apple-darwin.from-2.9.9.bsdiff",
		},
		want: map[string]string{
			"linux/amd64":   "deno-x86_64-unknown-linux-gnu.zip",
			"linux/arm64":   "deno-aarch64-unknown-linux-gnu.zip",
			"darwin/amd64":  "deno-x86_64-apple-darwin.zip",
			"darwin/arm64":  "deno-aarch64-apple-darwin.zip",
			"windows/amd64": "deno-x86_64-pc-windows-msvc.zip",
			"windows/arm64": "deno-aarch64-pc-windows-msvc.zip",
		},
	},
	{
		sdk: GH, ver: "2.108.0",
		assets: []string{
			"gh_2.108.0_linux_amd64.tar.gz", "gh_2.108.0_linux_arm64.tar.gz", "gh_2.108.0_linux_386.tar.gz",
			"gh_2.108.0_linux_arm64.deb", "gh_2.108.0_linux_arm64.rpm", "gh_2.108.0_linux_armv6.tar.gz",
			"gh_2.108.0_macOS_amd64.zip", "gh_2.108.0_macOS_arm64.zip", "gh_2.108.0_macOS_universal.pkg",
			"gh_2.108.0_windows_amd64.zip", "gh_2.108.0_windows_arm64.zip", "gh_2.108.0_windows_arm64.msi",
			"gh_2.108.0_windows_386.zip", "gh_2.108.0_checksums.txt",
		},
		want: map[string]string{
			"linux/amd64":   "gh_2.108.0_linux_amd64.tar.gz",
			"linux/arm64":   "gh_2.108.0_linux_arm64.tar.gz",
			"darwin/amd64":  "gh_2.108.0_macOS_amd64.zip",
			"darwin/arm64":  "gh_2.108.0_macOS_arm64.zip",
			"windows/amd64": "gh_2.108.0_windows_amd64.zip",
			"windows/arm64": "gh_2.108.0_windows_arm64.zip",
		},
	},
	{
		sdk: CMake, ver: "4.5.2",
		assets: []string{
			"cmake-4.5.2-linux-x86_64.tar.gz", "cmake-4.5.2-linux-aarch64.tar.gz",
			"cmake-4.5.2-linux-x86_64.sh", "cmake-4.5.2-linux-aarch64.sh",
			"cmake-4.5.2-macos-universal.tar.gz", "cmake-4.5.2-macos-universal.dmg",
			"cmake-4.5.2-macos10.10-universal.tar.gz", "cmake-4.5.2-macos10.10-universal.dmg",
			"cmake-4.5.2-windows-x86_64.zip", "cmake-4.5.2-windows-x86_64.msi",
			"cmake-4.5.2-windows-arm64.zip", "cmake-4.5.2-windows-arm64.msi",
			"cmake-4.5.2-windows-i386.zip", "cmake-4.5.2-sunos-sparc64.tar.gz",
			"cmake-4.5.2.tar.gz", "cmake-4.5.2.zip",
		},
		want: map[string]string{
			"linux/amd64":   "cmake-4.5.2-linux-x86_64.tar.gz",
			"linux/arm64":   "cmake-4.5.2-linux-aarch64.tar.gz",
			"darwin/amd64":  "cmake-4.5.2-macos-universal.tar.gz",
			"darwin/arm64":  "cmake-4.5.2-macos-universal.tar.gz",
			"windows/amd64": "cmake-4.5.2-windows-x86_64.zip",
			"windows/arm64": "cmake-4.5.2-windows-arm64.zip",
		},
	},
	{
		sdk: Kustomize, ver: "5.8.3",
		assets: []string{
			"kustomize_v5.8.3_darwin_amd64.tar.gz", "kustomize_v5.8.3_darwin_arm64.tar.gz",
			"kustomize_v5.8.3_linux_amd64.tar.gz", "kustomize_v5.8.3_linux_arm64.tar.gz",
			"kustomize_v5.8.3_windows_amd64.zip", "kustomize_v5.8.3_windows_arm64.zip",
			"kustomize_v5.8.3_linux_ppc64le.tar.gz", "kustomize_v5.8.3_linux_s390x.tar.gz",
		},
		want: map[string]string{
			"linux/amd64":   "kustomize_v5.8.3_linux_amd64.tar.gz",
			"linux/arm64":   "kustomize_v5.8.3_linux_arm64.tar.gz",
			"darwin/amd64":  "kustomize_v5.8.3_darwin_amd64.tar.gz",
			"darwin/arm64":  "kustomize_v5.8.3_darwin_arm64.tar.gz",
			"windows/amd64": "kustomize_v5.8.3_windows_amd64.zip",
			"windows/arm64": "kustomize_v5.8.3_windows_arm64.zip",
		},
	},
	{
		sdk: Just, ver: "1.60.0",
		assets: []string{
			"just-1.60.0-x86_64-unknown-linux-musl.tar.gz", "just-1.60.0-aarch64-unknown-linux-musl.tar.gz",
			"just-1.60.0-x86_64-apple-darwin.tar.gz", "just-1.60.0-aarch64-apple-darwin.tar.gz",
			"just-1.60.0-x86_64-pc-windows-msvc.zip", "just-1.60.0-aarch64-pc-windows-msvc.zip",
			"just-1.60.0-arm-unknown-linux-musleabihf.tar.gz", "just-1.60.0-armv7-unknown-linux-musleabihf.tar.gz",
			"just-1.60.0-loongarch64-unknown-linux-musl.tar.gz", "just-1.60.0-riscv64gc-unknown-linux-musl.tar.gz",
			"CHANGELOG.md",
		},
		want: map[string]string{
			"linux/amd64":   "just-1.60.0-x86_64-unknown-linux-musl.tar.gz",
			"linux/arm64":   "just-1.60.0-aarch64-unknown-linux-musl.tar.gz",
			"darwin/amd64":  "just-1.60.0-x86_64-apple-darwin.tar.gz",
			"darwin/arm64":  "just-1.60.0-aarch64-apple-darwin.tar.gz",
			"windows/amd64": "just-1.60.0-x86_64-pc-windows-msvc.zip",
			"windows/arm64": "just-1.60.0-aarch64-pc-windows-msvc.zip",
		},
	},
	{
		sdk: Nushell, ver: "0.118.0",
		assets: []string{
			"nu-0.118.0-x86_64-unknown-linux-gnu.tar.gz", "nu-0.118.0-aarch64-unknown-linux-gnu.tar.gz",
			"nu-0.118.0-x86_64-apple-darwin.tar.gz", "nu-0.118.0-aarch64-apple-darwin.tar.gz",
			"nu-0.118.0-x86_64-pc-windows-msvc.zip", "nu-0.118.0-aarch64-pc-windows-msvc.zip",
			"nu-0.118.0-x86_64-unknown-linux-musl.tar.gz", "nu-0.118.0-aarch64-unknown-linux-musl.tar.gz",
			"nu-0.118.0-x86_64-pc-windows-msvc.msi", "nu-0.118.0-aarch64-pc-windows-msvc.msi",
			"nu-0.118.0-armv7-unknown-linux-gnu.tar.gz", "nu-0.118.0-riscv64gc-unknown-linux-gnu.tar.gz",
		},
		want: map[string]string{
			"linux/amd64":   "nu-0.118.0-x86_64-unknown-linux-gnu.tar.gz",
			"linux/arm64":   "nu-0.118.0-aarch64-unknown-linux-gnu.tar.gz",
			"darwin/amd64":  "nu-0.118.0-x86_64-apple-darwin.tar.gz",
			"darwin/arm64":  "nu-0.118.0-aarch64-apple-darwin.tar.gz",
			"windows/amd64": "nu-0.118.0-x86_64-pc-windows-msvc.zip",
			"windows/arm64": "nu-0.118.0-aarch64-pc-windows-msvc.zip",
		},
	},
	{
		// duckdb-static-libs-<target>.tar.gz shares the "-<target>.tar.gz"
		// ending, so the suffix carries the "duckdb-cli-" prefix.
		sdk: DuckDB, ver: "2.0.1",
		assets: []string{
			"duckdb-cli-linux-amd64.tar.gz", "duckdb-cli-linux-arm64.tar.gz",
			"duckdb-cli-osx-amd64.tar.gz", "duckdb-cli-osx-arm64.tar.gz", "duckdb-cli-osx-universal.tar.gz",
			"duckdb-cli-windows-amd64.zip", "duckdb-cli-windows-arm64.zip",
			"duckdb-cli-windows-amd64.tar.gz", "duckdb-cli-windows-arm64.tar.gz",
			"duckdb-cli-linux-amd64-musl.tar.gz", "duckdb-cli-linux-arm64-musl.tar.gz",
			"duckdb-static-libs-linux-amd64.tar.gz", "duckdb-static-libs-osx-arm64.tar.gz",
			"libduckdb-src.zip",
		},
		want: map[string]string{
			"linux/amd64":   "duckdb-cli-linux-amd64.tar.gz",
			"linux/arm64":   "duckdb-cli-linux-arm64.tar.gz",
			"darwin/amd64":  "duckdb-cli-osx-amd64.tar.gz",
			"darwin/arm64":  "duckdb-cli-osx-arm64.tar.gz",
			"windows/amd64": "duckdb-cli-windows-amd64.zip",
			"windows/arm64": "duckdb-cli-windows-arm64.zip",
		},
	},
	{
		sdk: K9s, ver: "0.60.0",
		assets: []string{
			"k9s_Linux_amd64.tar.gz", "k9s_Linux_arm64.tar.gz", "k9s_Linux_armv7.tar.gz",
			"k9s_Darwin_amd64.tar.gz", "k9s_Darwin_arm64.tar.gz",
			"k9s_Darwin_arm64.tar.gz.sbom.json",
			"k9s_Windows_amd64.zip", "k9s_Windows_arm64.zip",
			"k9s_Freebsd_amd64.tar.gz", "k9s_Linux_ppc64le.tar.gz",
		},
		want: map[string]string{
			"linux/amd64":   "k9s_Linux_amd64.tar.gz",
			"linux/arm64":   "k9s_Linux_arm64.tar.gz",
			"darwin/amd64":  "k9s_Darwin_amd64.tar.gz",
			"darwin/arm64":  "k9s_Darwin_arm64.tar.gz",
			"windows/amd64": "k9s_Windows_amd64.zip",
			"windows/arm64": "k9s_Windows_arm64.zip",
		},
	},
	{
		sdk: Buf, ver: "1.76.0",
		assets: []string{
			"buf-Linux-x86_64.tar.gz", "buf-Linux-aarch64.tar.gz",
			"buf-Darwin-x86_64.tar.gz", "buf-Darwin-arm64.tar.gz",
			"buf-Windows-x86_64.zip", "buf-Windows-arm64.zip",
			"buf-Linux-x86_64", "buf-Darwin-arm64", "buf-Windows-arm64.exe",
			"protoc-gen-buf-breaking-Linux-x86_64.tar.gz", "protoc-gen-buf-lint-Darwin-arm64.tar.gz",
			"buf-FreeBSD-x86_64.tar.gz", "buf-Linux-armv7.tar.gz",
		},
		want: map[string]string{
			"linux/amd64":   "buf-Linux-x86_64.tar.gz",
			"linux/arm64":   "buf-Linux-aarch64.tar.gz",
			"darwin/amd64":  "buf-Darwin-x86_64.tar.gz",
			"darwin/arm64":  "buf-Darwin-arm64.tar.gz",
			"windows/amd64": "buf-Windows-x86_64.zip",
			"windows/arm64": "buf-Windows-arm64.zip",
		},
	},
	{
		sdk: OpenTofu, ver: "1.13.14",
		assets: []string{
			"tofu_1.13.14_linux_amd64.tar.gz", "tofu_1.13.14_linux_arm64.tar.gz",
			"tofu_1.13.14_darwin_amd64.tar.gz", "tofu_1.13.14_darwin_arm64.tar.gz",
			"tofu_1.13.14_windows_amd64.zip", "tofu_1.13.14_windows_arm64.zip",
			"tofu_1.13.14_linux_amd64.zip", "tofu_1.13.14_darwin_arm64.zip",
			"tofu_1.13.14_windows_amd64.tar.gz", "tofu_1.13.14_windows_arm64.tar.gz",
			"tofu_1.13.14_linux_386.tar.gz", "tofu_1.13.14_freebsd_amd64.tar.gz",
			"tofu_1.13.14_linux_amd64.zip.sig",
		},
		want: map[string]string{
			"linux/amd64":   "tofu_1.13.14_linux_amd64.tar.gz",
			"linux/arm64":   "tofu_1.13.14_linux_arm64.tar.gz",
			"darwin/amd64":  "tofu_1.13.14_darwin_amd64.tar.gz",
			"darwin/arm64":  "tofu_1.13.14_darwin_arm64.tar.gz",
			"windows/amd64": "tofu_1.13.14_windows_amd64.zip",
			"windows/arm64": "tofu_1.13.14_windows_arm64.zip",
		},
	},
}

// TestNewDataOnlySdksPickTheRightAsset walks every data-only SDK added in the
// first batch across all six platform combos against the real release's asset
// list (decoys included).
func TestNewDataOnlySdksPickTheRightAsset(t *testing.T) {
	for _, tc := range newSdkAssetCases {
		t.Run(string(tc.sdk), func(t *testing.T) {
			def, ok := DefaultCatalog().Definition(tc.sdk)
			if !ok {
				t.Fatalf("no %s definition in the catalog", tc.sdk)
			}
			assets := make([]githubAsset, 0, len(tc.assets))
			for _, name := range tc.assets {
				assets = append(assets, githubAsset{Name: name, BrowserDownloadURL: "https://example.invalid/" + name})
			}
			g := newGenericFetcher(nil, nil, def)
			spec := def.Backend
			for plat, want := range tc.want {
				goos, goarch, _ := strings.Cut(plat, "/")
				url, name, ok := g.pickGithubAsset(spec, tc.ver, assets, goos, goarch)
				if !ok {
					t.Errorf("%s: no asset for %s", plat, plat)
					continue
				}
				if name != want {
					t.Errorf("%s: picked %q, want %q", plat, name, want)
				}
				if url == "" {
					t.Errorf("%s: empty download URL for %q", plat, want)
				}
			}
		})
	}
}

// TestHelmBuildsItsURLFromThePlatformsTable pins the helm spec: its GitHub
// release carries only signatures, the archives live on get.helm.sh and the
// URL is built from {{platform}}/{{ext}} rather than matched against assets.
func TestHelmBuildsItsURLFromThePlatformsTable(t *testing.T) {
	def, ok := DefaultCatalog().Definition(Helm)
	if !ok {
		t.Fatal("no Helm definition")
	}
	if len(def.Backend.AssetSuffixes) != 0 {
		t.Fatalf("helm must use urlTemplate, not asset suffixes (has %v)", def.Backend.AssetSuffixes)
	}
	g := newGenericFetcher(nil, nil, def)
	want := map[string]string{
		"linux/amd64":   "https://get.helm.sh/helm-v4.3.3-linux-amd64.tar.gz",
		"linux/arm64":   "https://get.helm.sh/helm-v4.3.3-linux-arm64.tar.gz",
		"darwin/amd64":  "https://get.helm.sh/helm-v4.3.3-darwin-amd64.tar.gz",
		"darwin/arm64":  "https://get.helm.sh/helm-v4.3.3-darwin-arm64.tar.gz",
		"windows/amd64": "https://get.helm.sh/helm-v4.3.3-windows-amd64.zip",
		"windows/arm64": "https://get.helm.sh/helm-v4.3.3-windows-arm64.zip",
	}
	for plat, wantURL := range want {
		goos, goarch, _ := strings.Cut(plat, "/")
		url, name := g.renderTemplates("4.3.3", goos, goarch)
		if url != wantURL {
			t.Errorf("%s: url = %q, want %q", plat, url, wantURL)
		}
		if name == "" {
			t.Errorf("%s: empty file name", plat)
		}
	}
}

// TestNewSdkTagToVersion pins the tag → version rules the new specs rely on,
// including the repos whose release lists mix several modules' tags.
func TestNewSdkTagToVersion(t *testing.T) {
	c := DefaultCatalog()
	spec := func(id SdkType) BackendSpec {
		def, ok := c.Definition(id)
		if !ok {
			t.Fatalf("no %s definition", id)
		}
		return def.Backend
	}
	cases := []struct {
		sdk  SdkType
		tag  string
		want string // "" = the tag must be rejected
	}{
		{UV, "0.14.0", "0.14.0"},
		{Bun, "bun-v1.5.0", "1.5.0"},
		{Deno, "v2.9.10", "2.9.10"},
		{GH, "v2.108.0", "2.108.0"},
		{CMake, "v4.5.2", "4.5.2"},
		{CMake, "v4.5.0-rc3", ""},
		{Helm, "v4.3.3", "4.3.3"},
		{Helm, "v3.22.2", "3.22.2"},
		{Helm, "v4.3.0-rc.1", ""},
		{Kustomize, "kustomize/v5.8.3", "5.8.3"},
		{Kustomize, "v3.3.1", "3.3.1"},
		{Kustomize, "kyaml/v0.21.3", ""},
		{Kustomize, "cmd/config/v0.21.3", ""},
		{Kustomize, "api/v0.21.3", ""},
		{Kustomize, "pluginator/v1.0.0", ""},
		{Kustomize, "pseudo/v0.1.0", ""},
		{Just, "1.60.0", "1.60.0"},
		{Nushell, "0.118.0", "0.118.0"},
		{DuckDB, "v2.0.1", "2.0.1"},
		{K9s, "v0.60.0", "0.60.0"},
		{Buf, "v1.76.0", "1.76.0"},
		{OpenTofu, "v1.13.14", "1.13.14"},
		{OpenTofu, "v1.14.0-rc1", ""},
	}
	for _, tc := range cases {
		got, ok := versionFromGithubTag(spec(tc.sdk), tc.tag)
		if tc.want == "" {
			if ok {
				t.Errorf("%s: tag %q was accepted as %q, want rejected", tc.sdk, tc.tag, got)
			}
			continue
		}
		if !ok || got != tc.want {
			t.Errorf("%s: tag %q = (%q, %v), want %q", tc.sdk, tc.tag, got, ok, tc.want)
		}
	}
}

// TestDigestFromSidecar pins the sidecar shapes the new SDKs ship: the plain
// sha256sum line (uv, helm, deno on unix) and PowerShell's Get-FileHash block
// (deno's Windows archives), which a naive "first field" read turned into a
// checksum mismatch (exit 4) on the Windows VM.
func TestDigestFromSidecar(t *testing.T) {
	const sum = "ca251cc3a3e5372d6e3e45fe897f618b85b810996d23397d5c07c2581e7d0b85"
	cases := []struct {
		name string
		body string
		want string
	}{
		{"sha256sum line", sum + "  deno-aarch64-apple-darwin.zip\n", sum},
		{"hash only", sum + "\n", sum},
		{"powershell Get-FileHash block",
			"\nAlgorithm : SHA256\nHash      : " + strings.ToUpper(sum) + "\nPath      : D:\\a\\deno\\deno\\target\\release\\x.zip\n",
			strings.ToUpper(sum)},
		{"no digest", "not a checksum\n", ""},
		{"short hex token is not a sha256", "abc123  file.zip\n", ""},
	}
	for _, tc := range cases {
		if got := digestFromSidecar(tc.body); got != tc.want {
			t.Errorf("%s: digestFromSidecar = %q, want %q", tc.name, got, tc.want)
		}
	}
}
