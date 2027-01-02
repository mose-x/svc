package sdk

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The SDKs added in the second data-only batch -- protoc, terraform, zig,
// kubectl, sbt, Kotlin -- plus the three traits they needed: a supported
// platform list (protoc has no windows/arm64 build), prerequisites (sbt and
// Kotlin are JVM launchers and need a jdk) and a raw-binary install (kubectl
// ships a bare executable, not an archive).
//
// The fixtures below are shapes copied from the real feeds on 2027-01-03
// (GitHub releases API, releases.hashicorp.com/terraform/index.json,
// ziglang.org/download/index.json), decoys included.

type secondBatchAssetCase struct {
	sdk    SdkType
	ver    string
	assets []string
	// want maps "goos/goarch" to the asset name pickGithubAsset must select.
	want map[string]string
}

var secondBatchAssetCases = []secondBatchAssetCase{
	{
		// protoc ships no windows/arm64 build: five rows in the targets table,
		// and an osx-universal_binary zip that must NOT win over the per-arch
		// osx-* zips.
		sdk: Protoc, ver: "37.1",
		assets: []string{
			"protobuf-37.1.bazel.tar.gz", "protobuf-37.1.tar.gz", "protobuf-37.1.zip",
			"protoc-37.1-linux-aarch_64.zip", "protoc-37.1-linux-ppcle_64.zip", "protoc-37.1-linux-s390_64.zip",
			"protoc-37.1-linux-x86_32.zip", "protoc-37.1-linux-x86_64.zip",
			"protoc-37.1-osx-aarch_64.zip", "protoc-37.1-osx-universal_binary.zip", "protoc-37.1-osx-x86_64.zip",
			"protoc-37.1-win32.zip", "protoc-37.1-win64.zip", "tool_integrity.bzl",
		},
		want: map[string]string{
			"linux/amd64":   "protoc-37.1-linux-x86_64.zip",
			"linux/arm64":   "protoc-37.1-linux-aarch_64.zip",
			"darwin/amd64":  "protoc-37.1-osx-x86_64.zip",
			"darwin/arm64":  "protoc-37.1-osx-aarch_64.zip",
			"windows/amd64": "protoc-37.1-win64.zip",
		},
	},
	{
		// sbt: one tgz for every unix host, a zip for windows; the .asc and
		// .sha256 sidecars share the stem and must not win, and the msi is not
		// what svc installs. The suffix carries {{version}} so it names the
		// archive exactly.
		sdk: Sbt, ver: "2.1.4",
		assets: []string{
			"sbt-2.1.4.msi", "sbt-2.1.4.msi.asc", "sbt-2.1.4.msi.sha256",
			"sbt-2.1.4.tgz", "sbt-2.1.4.tgz.asc", "sbt-2.1.4.tgz.sha256",
			"sbt-2.1.4.zip", "sbt-2.1.4.zip.asc", "sbt-2.1.4.zip.sha256",
		},
		want: map[string]string{
			"linux/amd64":   "sbt-2.1.4.tgz",
			"linux/arm64":   "sbt-2.1.4.tgz",
			"darwin/amd64":  "sbt-2.1.4.tgz",
			"darwin/arm64":  "sbt-2.1.4.tgz",
			"windows/amd64": "sbt-2.1.4.zip",
			"windows/arm64": "sbt-2.1.4.zip",
		},
	},
	{
		// Kotlin: kotlin-compiler-<ver>.zip is one of ~27 assets -- graalvm
		// native images, kotlin-native-prebuilt, embeddable jars, spdx and
		// sha256 sidecars. A bare ".zip" suffix would be a coin flip; the
		// {{version}} suffix names the compiler archive alone.
		sdk: Kotlin, ver: "2.5.0",
		assets: []string{
			"kotlin-compiler-2.5.0.spdx.json", "kotlin-compiler-2.5.0.zip", "kotlin-compiler-2.5.0.zip.sha256",
			"kotlin-compiler-embeddable-2.5.0.jar", "kotlin-gradle-plugin-2.5.0.jar",
			"kotlin-compiler-graalvm-native-image-linux-x86_64-2.5.0.tar.gz",
			"kotlin-compiler-graalvm-native-image-macos-aarch64-2.5.0.tar.gz",
			"kotlin-compiler-graalvm-native-image-windows-x86_64-2.5.0.zip",
			"kotlin-native-prebuilt-2.5.0-linux-x86_64.tar.gz",
			"kotlin-native-prebuilt-2.5.0-macos-aarch64.tar.gz",
			"kotlin-native-prebuilt-2.5.0-windows-x86_64.zip",
			"kotlin-native-prebuilt-linux-x86_64-2.5.0.tar.gz.sha256",
			"maven-2.5.0-sha256.txt",
		},
		want: map[string]string{
			"linux/amd64":   "kotlin-compiler-2.5.0.zip",
			"linux/arm64":   "kotlin-compiler-2.5.0.zip",
			"darwin/amd64":  "kotlin-compiler-2.5.0.zip",
			"darwin/arm64":  "kotlin-compiler-2.5.0.zip",
			"windows/amd64": "kotlin-compiler-2.5.0.zip",
			"windows/arm64": "kotlin-compiler-2.5.0.zip",
		},
	},
}

func TestSecondBatchSdksPickTheRightAsset(t *testing.T) {
	for _, tc := range secondBatchAssetCases {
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
					t.Errorf("%s: no asset for %s", tc.sdk, plat)
					continue
				}
				if name != want {
					t.Errorf("%s %s: picked %q, want %q", tc.sdk, plat, name, want)
				}
				if url == "" {
					t.Errorf("%s %s: empty download URL for %q", tc.sdk, plat, want)
				}
			}
		})
	}
}

// TestKubectlBuildsItsRawBinaryURLFromThePlatformsTable pins kubectl: the
// GitHub release carries no assets at all, the download is a bare executable
// under dl.k8s.io named by {{os}}/{{arch}}/{{ext}}, and no target token is
// involved (so the github backend's availability gate never asks for one).
func TestKubectlBuildsItsRawBinaryURLFromThePlatformsTable(t *testing.T) {
	def, ok := DefaultCatalog().Definition(Kubectl)
	if !ok {
		t.Fatal("no kubectl definition")
	}
	if len(def.Backend.AssetSuffixes) != 0 {
		t.Fatalf("kubectl must use urlTemplate, not asset suffixes (has %v)", def.Backend.AssetSuffixes)
	}
	if specNeedsTarget(def.Backend) {
		t.Error("kubectl's spec has no target token; specNeedsTarget must be false or the availability gate misfires")
	}
	g := newGenericFetcher(nil, nil, def)
	want := map[string]struct{ url, name string }{
		"linux/amd64":   {"https://dl.k8s.io/release/v1.38.0/bin/linux/amd64/kubectl", "kubectl"},
		"linux/arm64":   {"https://dl.k8s.io/release/v1.38.0/bin/linux/arm64/kubectl", "kubectl"},
		"darwin/amd64":  {"https://dl.k8s.io/release/v1.38.0/bin/darwin/amd64/kubectl", "kubectl"},
		"darwin/arm64":  {"https://dl.k8s.io/release/v1.38.0/bin/darwin/arm64/kubectl", "kubectl"},
		"windows/amd64": {"https://dl.k8s.io/release/v1.38.0/bin/windows/amd64/kubectl.exe", "kubectl.exe"},
		"windows/arm64": {"https://dl.k8s.io/release/v1.38.0/bin/windows/arm64/kubectl.exe", "kubectl.exe"},
	}
	for plat, w := range want {
		goos, goarch, _ := strings.Cut(plat, "/")
		url, name := g.renderTemplates("1.38.0", goos, goarch)
		if url != w.url {
			t.Errorf("%s: url = %q, want %q", plat, url, w.url)
		}
		if name != w.name {
			t.Errorf("%s: file name = %q, want %q", plat, name, w.name)
		}
	}
}

const terraformIndexFixture = `{
  "name": "terraform",
  "versions": {
    "0.1.0": {"version": "0.1.0", "builds": [
      {"arch": "amd64", "filename": "terraform_0.1.0_darwin_amd64.zip", "os": "darwin", "url": "https://releases.hashicorp.com/terraform/0.1.0/terraform_0.1.0_darwin_amd64.zip", "version": "0.1.0"},
      {"arch": "amd64", "filename": "terraform_0.1.0_linux_amd64.zip", "os": "linux", "url": "https://releases.hashicorp.com/terraform/0.1.0/terraform_0.1.0_linux_amd64.zip", "version": "0.1.0"}
    ]},
    "1.17.0-rc2": {"version": "1.17.0-rc2", "builds": [
      {"arch": "arm64", "filename": "terraform_1.17.0-rc2_darwin_arm64.zip", "os": "darwin", "url": "https://releases.hashicorp.com/terraform/1.17.0-rc2/terraform_1.17.0-rc2_darwin_arm64.zip", "version": "1.17.0-rc2"}
    ]},
    "1.17.3": {"version": "1.17.3", "builds": [
      {"arch": "amd64", "filename": "terraform_1.17.3_darwin_amd64.zip", "os": "darwin", "url": "https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_darwin_amd64.zip", "version": "1.17.3"},
      {"arch": "arm64", "filename": "terraform_1.17.3_darwin_arm64.zip", "os": "darwin", "url": "https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_darwin_arm64.zip", "version": "1.17.3"},
      {"arch": "amd64", "filename": "terraform_1.17.3_linux_amd64.zip", "os": "linux", "url": "https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_linux_amd64.zip", "version": "1.17.3"},
      {"arch": "arm64", "filename": "terraform_1.17.3_windows_arm64.zip", "os": "windows", "url": "https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_windows_arm64.zip", "version": "1.17.3"}
    ]}
  }
}`

// TestTerraformParsesTheHashiCorpObjectIndex pins terraform's json-object-index
// spec against the shape of releases.hashicorp.com/terraform/index.json: the
// version map sits under "versions", each record carries a builds[] array
// picked by os/arch, prereleases drop by name, and a version with no build for
// this host is not offered for it.
func TestTerraformParsesTheHashiCorpObjectIndex(t *testing.T) {
	def, ok := DefaultCatalog().Definition(Terraform)
	if !ok {
		t.Fatal("no terraform definition")
	}
	spec := def.Backend

	for _, tc := range []struct {
		goos, goarch string
		want         []string // descending, as FetchRemoteVersions sorts
	}{
		{"darwin", "arm64", []string{"1.17.3"}},
		{"linux", "amd64", []string{"1.17.3", "0.1.0"}},
		{"windows", "arm64", []string{"1.17.3"}},
		{"windows", "amd64", nil}, // no windows/amd64 build in the fixture
	} {
		got, err := parseJSONObjectIndex(spec, []byte(terraformIndexFixture), tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("%s/%s: parseJSONObjectIndex: %v", tc.goos, tc.goarch, err)
		}
		var vers []string
		for _, v := range got {
			vers = append(vers, v.Version)
		}
		slices.Sort(vers)
		slices.Sort(tc.want)
		if !slices.Equal(vers, tc.want) {
			t.Errorf("%s/%s: versions = %v, want %v", tc.goos, tc.goarch, vers, tc.want)
		}
	}

	got, err := parseJSONObjectIndex(spec, []byte(terraformIndexFixture), "darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("darwin/arm64: got %d versions, want 1", len(got))
	}
	const wantURL = "https://releases.hashicorp.com/terraform/1.17.3/terraform_1.17.3_darwin_arm64.zip"
	if got[0].DownloadURL != wantURL {
		t.Errorf("DownloadURL = %q, want %q", got[0].DownloadURL, wantURL)
	}
	if got[0].FileName != "terraform_1.17.3_darwin_arm64.zip" {
		t.Errorf("FileName = %q", got[0].FileName)
	}

	// FetchChecksum looks the archive up by name in the SHA256SUMS manifest;
	// the name comes from the fileNameTemplate, which has no {{asset}} in it
	// for exactly that reason.
	g := newGenericFetcher(nil, nil, def)
	if _, name := g.renderTemplates("1.17.3", "darwin", "arm64"); name != "terraform_1.17.3_darwin_arm64.zip" {
		t.Errorf("renderTemplates fileName = %q, want terraform_1.17.3_darwin_arm64.zip", name)
	}
}

const zigIndexFixture = `{
  "master": {"version": "0.18.0-dev.2093+9608999b2", "date": "2027-01-01",
    "x86_64-linux": {"tarball": "https://ziglang.org/builds/zig-x86_64-linux-0.18.0-dev.2093+9608999b2.tar.xz", "shasum": "m1"}},
  "0.17.1": {"version": "0.17.1", "date": "2026-11-02",
    "src": {"tarball": "https://ziglang.org/download/0.17.1/zig-0.17.1.tar.xz", "shasum": "src"},
    "x86_64-macos": {"tarball": "https://ziglang.org/download/0.17.1/zig-x86_64-macos-0.17.1.tar.xz", "shasum": "s-x86-mac"},
    "aarch64-macos": {"tarball": "https://ziglang.org/download/0.17.1/zig-aarch64-macos-0.17.1.tar.xz", "shasum": "s-arm-mac"},
    "x86_64-linux": {"tarball": "https://ziglang.org/download/0.17.1/zig-x86_64-linux-0.17.1.tar.xz", "shasum": "s-x86-linux"},
    "aarch64-linux": {"tarball": "https://ziglang.org/download/0.17.1/zig-aarch64-linux-0.17.1.tar.xz", "shasum": "s-arm-linux"},
    "x86_64-windows": {"tarball": "https://ziglang.org/download/0.17.1/zig-x86_64-windows-0.17.1.zip", "shasum": "s-x86-win"},
    "aarch64-windows": {"tarball": "https://ziglang.org/download/0.17.1/zig-aarch64-windows-0.17.1.zip", "shasum": "s-arm-win"}},
  "0.1.1": {"version": "0.1.1", "date": "2017-10-17",
    "x86_64-windows": {"tarball": "https://ziglang.org/download/0.1.1/zig-x86_64-windows-0.1.1.zip", "shasum": "old-win"}}
}`

// TestZigParsesTheObjectIndex pins zig's json-object-index spec against
// ziglang.org/download/index.json: the document itself is the version map,
// "master" is not a version, each platform's archive is the object stored
// under the token the platforms table names, and the checksum is its shasum.
func TestZigParsesTheObjectIndex(t *testing.T) {
	def, ok := DefaultCatalog().Definition(Zig)
	if !ok {
		t.Fatal("no zig definition")
	}
	spec := def.Backend

	for _, tc := range []struct {
		goos, goarch string
		want         []string
	}{
		{"darwin", "arm64", []string{"0.17.1"}},
		{"linux", "amd64", []string{"0.17.1"}},
		{"windows", "amd64", []string{"0.1.1", "0.17.1"}},
	} {
		got, err := parseJSONObjectIndex(spec, []byte(zigIndexFixture), tc.goos, tc.goarch)
		if err != nil {
			t.Fatalf("%s/%s: parseJSONObjectIndex: %v", tc.goos, tc.goarch, err)
		}
		var vers []string
		for _, v := range got {
			vers = append(vers, v.Version)
		}
		slices.Sort(vers)
		want := slices.Clone(tc.want)
		slices.Sort(want)
		if !slices.Equal(vers, want) {
			t.Errorf("%s/%s: versions = %v, want %v", tc.goos, tc.goarch, vers, want)
		}
	}

	got, err := parseJSONObjectIndex(spec, []byte(zigIndexFixture), "darwin", "arm64")
	if err != nil {
		t.Fatal(err)
	}
	// "master" must never surface, whatever platform it has a build for.
	for _, v := range got {
		if strings.Contains(v.Version, "dev") || v.Version == "master" {
			t.Errorf("master surfaced as a version: %q", v.Version)
		}
	}
	var arm *VersionInfo
	for i := range got {
		if got[i].Version == "0.17.1" {
			arm = &got[i]
		}
	}
	if arm == nil {
		t.Fatal("0.17.1 missing for darwin/arm64")
	}
	const wantURL = "https://ziglang.org/download/0.17.1/zig-aarch64-macos-0.17.1.tar.xz"
	if arm.DownloadURL != wantURL {
		t.Errorf("DownloadURL = %q, want %q", arm.DownloadURL, wantURL)
	}
	if arm.FileName != "zig-aarch64-macos-0.17.1.tar.xz" {
		t.Errorf("FileName = %q", arm.FileName)
	}
	if arm.ReleaseDate != "2026-11-02" {
		t.Errorf("ReleaseDate = %q, want 2026-11-02", arm.ReleaseDate)
	}

	// FetchChecksum reads shasum off the same per-platform object. The host's
	// own token decides which one, so the expectation is looked up per host.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, zigIndexFixture)
	}))
	defer srv.Close()
	spec.URL = srv.URL
	f := backendFetcher(t, "zig", spec)
	sum, err := f.FetchChecksum("0.17.1")
	if err != nil {
		t.Fatalf("FetchChecksum: %v", err)
	}
	hostSum := map[string]string{
		"x86_64-macos": "s-x86-mac", "aarch64-macos": "s-arm-mac",
		"x86_64-linux": "s-x86-linux", "aarch64-linux": "s-arm-linux",
		"x86_64-windows": "s-x86-win", "aarch64-windows": "s-arm-win",
	}[spec.Platforms[runtime.GOOS+"/"+runtime.GOARCH].Platform]
	if sum != hostSum {
		t.Errorf("FetchChecksum = %q, want %q for %s/%s", sum, hostSum, runtime.GOOS, runtime.GOARCH)
	}
}

// TestSecondBatchTraits pins the three declarative traits this batch added:
// protoc's five-platform list, the jdk prerequisite of sbt and Kotlin, and
// kubectl's raw-binary download. The fetcher accessors must answer from the
// same data the catalog hands out.
func TestSecondBatchTraits(t *testing.T) {
	c := DefaultCatalog()

	got := c.SupportedPlatforms(Protoc)
	if len(got) != 5 || !PlatformSupported(got, "windows", "amd64") || PlatformSupported(got, "windows", "arm64") {
		t.Errorf("SupportedPlatforms(protoc) = %v, want the five combos without windows/arm64", got)
	}
	if !PlatformSupported(nil, "windows", "arm64") {
		t.Error("an empty SupportedPlatforms list must allow every platform")
	}
	if PlatformSupported([]string{"linux/amd64"}, "windows", "arm64") {
		t.Error("PlatformSupported accepted a combo outside the list")
	}

	for _, id := range []SdkType{Sbt, Kotlin} {
		if p := c.Prerequisites(id); !slices.Equal(p, []SdkType{JDK}) {
			t.Errorf("Prerequisites(%s) = %v, want [jdk]", id, p)
		}
	}
	for _, id := range c.Order() {
		if id != Sbt && id != Kotlin && len(c.Prerequisites(id)) != 0 {
			t.Errorf("%s has prerequisites %v; only sbt and Kotlin need a jdk", id, c.Prerequisites(id))
		}
		if id != Protoc && len(c.SupportedPlatforms(id)) != 0 {
			t.Errorf("%s lists supportedPlatforms %v; only protoc ships for fewer than all six", id, c.SupportedPlatforms(id))
		}
		if got := c.RawBinary(id); got != (id == Kubectl) {
			t.Errorf("RawBinary(%s) = %v, want %v", id, got, id == Kubectl)
		}
	}

	// The accessors hand out copies, like the rest of the catalog.
	ps := c.SupportedPlatforms(Protoc)
	ps[0] = "tampered"
	if c.SupportedPlatforms(Protoc)[0] == "tampered" {
		t.Error("SupportedPlatforms handed out the shared slice")
	}
	pr := c.Prerequisites(Kotlin)
	pr[0] = "tampered"
	if c.Prerequisites(Kotlin)[0] == "tampered" {
		t.Error("Prerequisites handed out the shared slice")
	}

	// A generic fetcher answers from the registry, like the layout accessors.
	def, _ := c.Definition(Protoc)
	f := newGenericFetcher(nil, nil, def)
	if !slices.Equal(f.SupportedPlatforms(), got) {
		t.Errorf("genericFetcher.SupportedPlatforms() = %v, want the catalog's %v", f.SupportedPlatforms(), got)
	}
	if f.RawBinary() {
		t.Error("protoc is an archive, not a raw binary")
	}
	kdef, _ := c.Definition(Kotlin)
	kf := newGenericFetcher(nil, nil, kdef)
	if !slices.Equal(kf.Prerequisites(), []SdkType{JDK}) {
		t.Errorf("genericFetcher.Prerequisites(kotlin) = %v, want [jdk]", kf.Prerequisites())
	}
}
