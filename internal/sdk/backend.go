package sdk

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/PuerkitoBio/goquery"

	"svc/internal/config"
	"svc/internal/logger"
)

// A backend is the declarative description of how an SDK's version list is
// fetched and how a download URL is built. With one in registry.json, an SDK
// needs no Go fetcher at all: newGenericFetcher reads the spec and implements
// VersionFetcher over it. That is the point of the whole registry exercise --
// adding an SDK becomes a data edit.
//
// Eight kinds exist today, each covering a shape a shipped fetcher used:
//
//   - json-index: a JSON array of records (nodejs.org/dist/index.json,
//     services.gradle.org/versions/all), or an object wrapping one behind
//     recordsField. Fields name the version, the date, the LTS marker and
//     optionally the download URL; require/exclude filter records by equality.
//   - json-object-index: a JSON object keyed by version whose values are
//     json-index-shaped records (ziglang.org/download/index.json; HashiCorp's
//     index.json wraps the same map under "versions"). The key is the version;
//     the per-platform archive is either a nested array chosen by assetMatch
//     (terraform's builds[]) or an object stored under the platform token
//     (zig's "x86_64-linux": {tarball, shasum}).
//   - html-listing: an Apache-style directory page (archive.apache.org). A
//     goquery selector yields link texts that are version directories.
//   - regex-listing: capture the version out of the raw page body (PHP's
//     Windows builds list); {{g2}} and friends template the URL.
//   - gcs-prefix-list: a GCS JSON listing of prefixes (Dart).
//   - github-releases: release tags and assets, paginated through the
//     mirror/token chain (Rust, Ruby, Perl, Python, PHP on Unix).
//   - adoptium: the two-level Adoptium API, majors then per-major assets (JDK).
//   - android-repository: the Android repository XML feed.
//
// A shape none of these covers still needs a new kind or a Go fetcher;
// internal/sdk/registry.json is where a kind is chosen (docs/adding-an-sdk.md).
type BackendSpec struct {
	// Kind selects the parser: "json-index", "html-listing", "regex-listing",
	// "gcs-prefix-list", "github-releases", "adoptium" or
	// "android-repository".
	Kind string `json:"kind"`
	// URL is the version-list endpoint.
	URL string `json:"url"`
	// MirrorHost is the hostname a per-SDK custom endpoint replaces, in both
	// the list URL and any download URL taken from the response. MirrorHosts
	// lists several (the .NET feed and its CDN are two hosts of one service).
	MirrorHost  string   `json:"mirrorHost,omitempty"`
	MirrorHosts []string `json:"mirrorHosts,omitempty"`

	// --- json-index ---
	// VersionField names the record field holding the version.
	VersionField string `json:"versionField,omitempty"`
	// VersionPrefix is stripped from the version (Node's "v").
	VersionPrefix string `json:"versionPrefix,omitempty"`
	// DateField names the release-date field, when the feed carries one.
	DateField string `json:"dateField,omitempty"`
	// LTSField names a field whose non-empty string value marks an LTS.
	LTSField string `json:"ltsField,omitempty"`
	// Require keeps only records whose fields equal these values.
	Require map[string]any `json:"require,omitempty"`
	// Exclude drops records whose fields equal these values.
	Exclude map[string]any `json:"exclude,omitempty"`
	// DownloadURLField names a record field holding the download URL. When
	// set it wins over URLTemplate (Gradle's feed carries the URL).
	DownloadURLField string `json:"downloadUrlField,omitempty"`
	// RecordsField extracts the record array from an object document
	// (Flutter's releases_{platform}.json wraps it in "releases").
	RecordsField string `json:"recordsField,omitempty"`
	// BaseURLField names a document field holding the download base URL,
	// addressable as {{base}} (Flutter's base_url).
	BaseURLField string `json:"baseURLField,omitempty"`
	// AssetField names the record field holding the archive path, addressable
	// as {{asset}}; with FileNameFromURL the name is its last path segment.
	AssetField string `json:"assetField,omitempty"`
	// DateRFC3339 parses DateField as RFC3339 and keeps the date part.
	DateRFC3339 bool `json:"dateRFC3339,omitempty"`
	// MajorField names the field the major version is read from when it is not
	// the version's own first component (.NET's channel-version).
	MajorField string `json:"majorField,omitempty"`
	// LTSEvenMajor marks LTS by an even major of MajorField (.NET's rule).
	LTSEvenMajor bool `json:"ltsEvenMajor,omitempty"`
	// VersionSkipContains drops versions containing any of these
	// (.NET preview/rc SDKs).
	VersionSkipContains []string `json:"versionSkipContains,omitempty"`
	// DedupPreferMatch keeps one record per version, preferring the entry whose
	// fields equal these values ({{target}} resolved), e.g. Flutter's
	// dart_sdk_arch matching the host.
	DedupPreferMatch map[string]string `json:"dedupPreferMatch,omitempty"`
	// AssetArrayField names a nested array of per-platform archives on each
	// record (go.dev's "files"); AssetMatch selects one by equality, with
	// {{os}}/{{arch}} substituted, and AssetNameField names its file name.
	// AssetChecksumField names the field holding the archive's sha256 where
	// the feed publishes one per asset (go.dev, and zig's per-platform object).
	AssetArrayField    string            `json:"assetArrayField,omitempty"`
	AssetMatch         map[string]string `json:"assetMatch,omitempty"`
	AssetNameField     string            `json:"assetNameField,omitempty"`
	AssetChecksumField string            `json:"assetChecksumField,omitempty"`

	// --- json-object-index ---
	// VersionsField locates the version map inside a document that wraps it
	// (HashiCorp's index.json keeps it under "versions"); empty means the
	// document itself is the map (ziglang.org/download/index.json).
	VersionsField string `json:"versionsField,omitempty"`
	// AssetURLField names the field inside a json-object-index record's
	// per-platform object that holds the download URL: zig stores each
	// platform under the token the platforms table names, as
	// "x86_64-linux": {tarball, shasum, size}. Its checksum field is
	// AssetChecksumField ("shasum").
	AssetURLField string `json:"assetURLField,omitempty"`

	// --- html-listing ---
	// Selector is the goquery selector for version links.
	Selector string `json:"selector,omitempty"`
	// TrimSuffix is stripped from each link text (Apache's trailing "/").
	TrimSuffix string `json:"trimSuffix,omitempty"`
	// ExcludeNames drops exact link texts ("", "..", "source").
	ExcludeNames []string `json:"excludeNames,omitempty"`
	// ExcludeContains drops link texts containing any of these (alpha/rc).
	ExcludeContains []string `json:"excludeContains,omitempty"`

	// --- shared ---
	// MinMajor drops versions whose first numeric component is below it.
	MinMajor int `json:"minMajor,omitempty"`
	// URLTemplate builds the download URL. Placeholders: {{version}},
	// {{platform}}, {{ext}}.
	URLTemplate string `json:"urlTemplate,omitempty"`
	// FileNameTemplate builds the archive file name ({{version}} etc.).
	FileNameTemplate string `json:"fileNameTemplate,omitempty"`
	// Platforms maps "goos/goarch" to the archive's platform token and
	// extension, for feeds whose URL is built rather than read.
	Platforms map[string]PlatformAsset `json:"platforms,omitempty"`
	// ChecksumURLTemplate, when set, points at a SHASUMS256-style file
	// ("<hash>  <filename>" per line); the generic fetcher then implements
	// ChecksumFetcher by matching the archive's file name.
	ChecksumURLTemplate string `json:"checksumURLTemplate,omitempty"`
	// ChecksumURL + ChecksumField read a checksum from a JSON feed instead of
	// a SHASUMS manifest (Strawberry Perl publishes sha256 per release).
	ChecksumURL   string `json:"checksumURL,omitempty"`
	ChecksumField string `json:"checksumField,omitempty"`
	// DownloadURLSuffix keeps only records whose download URL ends with it
	// (Strawberry Perl's "portable" field sometimes holds an .msi).
	DownloadURLSuffix string `json:"downloadURLSuffix,omitempty"`
	// FileNameFromURL takes the archive name from the URL's last path segment
	// instead of a template.
	FileNameFromURL bool `json:"fileNameFromURL,omitempty"`
	// Overrides replaces the whole spec on one GOOS, for SDKs whose Windows
	// feed is a different shape entirely (Perl/PHP: a JSON index, not GitHub).
	Overrides map[string]BackendSpec `json:"overrides,omitempty"`
	// Warnings maps "goos/goarch" to a one-time log warning (PHP on Windows
	// arm64 installs the x64 build under emulation).
	Warnings map[string]string `json:"warnings,omitempty"`

	// MajorURLTemplate is the per-major asset URL of the adoptium backend
	// ({{major}}/{{os}}/{{arch}}); PathPrefix and URLPrefix serve the Android
	// repository backend.
	MajorURLTemplate string `json:"majorURLTemplate,omitempty"`
	PathPrefix       string `json:"pathPrefix,omitempty"`
	URLPrefix        string `json:"urlPrefix,omitempty"`

	// --- gcs-prefix-list ---
	// PrefixesField / PageTokenField name the GCS JSON list response fields;
	// VersionSegment indexes the version inside each "/"-trimmed prefix.
	PrefixesField  string   `json:"prefixesField,omitempty"`
	PageTokenField string   `json:"pageTokenField,omitempty"`
	VersionSegment int      `json:"versionSegment,omitempty"`
	PrefixSkip     []string `json:"prefixSkip,omitempty"`
	MaxPages       int      `json:"maxPages,omitempty"`

	// --- regex-listing ---
	// Regex scans the raw body; VersionGroup names the capture holding the
	// version (default 1) and further captures are {{g2}}, {{g3}} in templates.
	Regex        string `json:"regex,omitempty"`
	VersionGroup int    `json:"versionGroup,omitempty"`

	// --- github-releases ---
	// Repos maps GOOS (and "default") to "owner/repo".
	Repos map[string]string `json:"repos,omitempty"`
	// Pages / PerPage bound the release pagination.
	Pages   int `json:"pages,omitempty"`
	PerPage int `json:"perPage,omitempty"`
	// ConcurrentPages fetches the pages in parallel and tolerates a failed
	// page as long as some page produced versions (python-build-standalone).
	ConcurrentPages bool `json:"concurrentPages,omitempty"`
	// TagPrefixes are stripped from the tag in order; TagCutAt then keeps the
	// part before the first occurrence (RubyInstaller's "3.2.2-1" -> "3.2.2").
	TagPrefixes []string `json:"tagPrefixes,omitempty"`
	TagCutAt    string   `json:"tagCutAt,omitempty"`
	// MinParts drops tags with fewer dot-separated components.
	MinParts int `json:"minParts,omitempty"`
	// TagExcludeContains drops tags containing any of these (Rust's
	// beta/nightly/alpha tags are releases too).
	TagExcludeContains []string `json:"tagExcludeContains,omitempty"`
	// ChecksumSidecarSuffix appends to the download URL to fetch a sidecar
	// checksum file (Rust's .sha256); the first whitespace field is the hash.
	ChecksumSidecarSuffix string `json:"checksumSidecarSuffix,omitempty"`
	// IncludeDrafts / IncludePrereleases opt back IN; drafts and prereleases
	// are skipped by default, as every concrete GitHub fetcher did.
	IncludeDrafts      bool `json:"includeDrafts,omitempty"`
	IncludePrereleases bool `json:"includePrereleases,omitempty"`
	// DateFromPublished reads published_at (RFC3339) as the release date.
	DateFromPublished bool `json:"dateFromPublished,omitempty"`
	// Targets maps "goos/goarch" to the token used in asset names.
	Targets map[string]string `json:"targets,omitempty"`
	// AssetSuffixes maps GOOS (and "default") to a PRIORITY list of asset-name
	// suffix templates ({{target}}, {{version}}); the first suffix that
	// matches an asset wins, which is how Ruby prefers the YJIT build over
	// no_yjit. {{version}} lets a spec name the archive exactly where the
	// release carries several zips (Kotlin's kotlin-compiler-<ver>.zip among
	// graalvm/native ones; sbt's sbt-<ver>.zip among msi/asc).
	AssetSuffixes map[string][]string `json:"assetSuffixes,omitempty"`
	// AssetRegex extracts the version from an ASSET name (python-build-
	// standalone tags are dates, not versions). {{suffix}} is replaced with
	// target + AssetSuffix. With DedupByVersion the newest page wins.
	AssetRegex     string `json:"assetRegex,omitempty"`
	AssetSuffix    string `json:"assetSuffix,omitempty"`
	DedupByVersion bool   `json:"dedupByVersion,omitempty"`
	// FallbackURLTemplate / FallbackFileNameTemplate build the archive when a
	// release carries no matching asset (RubyInstaller's constructed URL).
	FallbackURLTemplate      string `json:"fallbackURLTemplate,omitempty"`
	FallbackFileNameTemplate string `json:"fallbackFileNameTemplate,omitempty"`
}

// PlatformAsset is one platform's archive naming.
type PlatformAsset struct {
	Platform string `json:"platform"`
	Ext      string `json:"ext"`
	// OS overrides {{os}} when the feed's naming differs from GOOS
	// (macos vs darwin, windows vs windows).
	OS string `json:"os,omitempty"`
}

// genericFetcher is a VersionFetcher driven entirely by a BackendSpec.
type genericFetcher struct {
	cfg        *config.Config
	sm         *config.SettingsManager
	httpClient *http.Client
	def        Definition
}

func newGenericFetcher(cfg *config.Config, sm *config.SettingsManager, def Definition) *genericFetcher {
	return &genericFetcher{cfg: cfg, sm: sm, httpClient: &http.Client{Timeout: 30 * time.Second}, def: def}
}

func (f *genericFetcher) SetHTTPClient(client *http.Client) { f.httpClient = client }
func (f *genericFetcher) Type() SdkType                     { return f.def.ID }

func (f *genericFetcher) GetBinDirs() []string {
	return DefaultCatalog().BinDirs(f.def.ID, runtime.GOOS)
}
func (f *genericFetcher) GetExtraEnvVars() map[string]string {
	return DefaultCatalog().EnvVars(f.def.ID, runtime.GOOS)
}
func (f *genericFetcher) VerifyCommand() (string, []string) {
	return DefaultCatalog().VerifyCommand(f.def.ID, runtime.GOOS)
}
func (f *genericFetcher) StripArchiveTopDir() bool {
	return DefaultCatalog().StripArchiveTopDir(f.def.ID, runtime.GOOS)
}
func (f *genericFetcher) SupportedPlatforms() []string {
	return DefaultCatalog().SupportedPlatforms(f.def.ID)
}
func (f *genericFetcher) Prerequisites() []SdkType {
	return DefaultCatalog().Prerequisites(f.def.ID)
}
func (f *genericFetcher) RawBinary() bool {
	return DefaultCatalog().RawBinary(f.def.ID)
}
func (f *genericFetcher) GetLocalStatus() (*SdkStatus, error) {
	cmd, _ := DefaultCatalog().VerifyCommand(f.def.ID, runtime.GOOS)
	st := baseLocalStatus(f.cfg, f.def.ID, cmd)
	// Locate the PATH copy (SVC shims excluded) and classify it, exactly as the
	// concrete Node fetcher did: an external manager's copy must be reported so
	// the UI tells the user to keep using that tool instead of offering an
	// import that would fight the manager's shim setup.
	if !st.Configured {
		pathBinary := ResolveSystemCommand(cmd)
		c := ClassifyPathCopy(f.def.ID, pathBinary)
		if c.Hidden {
			// The Windows Store stub must not be offered as an importable
			// copy: executing it opens the Store.
			pathBinary = ""
		}
		st.PathConfigured = pathBinary != ""
		st.PathBinary = pathBinary
		st.ExternalManager = c.ExternalManager
		if st.PathConfigured && c.SystemProtected {
			st.SystemProtected = true
			st.SystemPath = pathBinary
		}
	}
	return st, nil
}

// digestFromSidecar picks the SHA-256 out of a sidecar file's body. Most
// sidecars are the sha256sum line ("<hash>  <file>"), but not all: Deno's
// Windows archives ship PowerShell's Get-FileHash layout
//
//	Algorithm : SHA256
//	Hash      : E596785F62CFF5B634258F31B09BB13DC4ED5D545E8A6DAAD387D48821CA009F
//	Path      : D:\a\...
//
// where the hash is neither the first field nor lowercase. The first token
// that is a 64-character hex string is the digest in both shapes; "" means
// the body has none and the caller falls back to its first field.
func digestFromSidecar(body string) string {
	for _, f := range strings.Fields(body) {
		if len(f) != 64 {
			continue
		}
		hexOnly := true
		for _, c := range f {
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				hexOnly = false
				break
			}
		}
		if hexOnly {
			return f
		}
	}
	return ""
}

// FetchChecksum implements ChecksumFetcher for feeds that publish a
// SHASUMS256-style manifest next to the archives.
func (f *genericFetcher) FetchChecksum(version string) (string, error) {
	spec := f.spec()
	if spec.ChecksumURL != "" && spec.ChecksumField != "" {
		return f.checksumFromJSONFeed(spec, version)
	}
	if spec.AssetArrayField != "" && spec.AssetChecksumField != "" {
		return f.checksumFromNestedAsset(spec, version)
	}
	if spec.Kind == "adoptium" {
		return f.adoptiumChecksum(spec, version)
	}
	if spec.Kind == "json-object-index" && spec.AssetChecksumField != "" {
		return f.checksumFromObjectIndex(spec, version)
	}
	if spec.ChecksumSidecarSuffix != "" {
		url, _, err := f.GetDownloadURL(version)
		if err != nil {
			return "", err
		}
		resp, err := f.httpClient.Get(url + spec.ChecksumSidecarSuffix)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", fmt.Errorf("checksum fetch failed: HTTP %d", resp.StatusCode)
		}
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return "", err
		}
		if sum := digestFromSidecar(string(body)); sum != "" {
			return sum, nil
		}
		if fields := strings.Fields(string(body)); len(fields) > 0 {
			return fields[0], nil
		}
		return "", nil
	}
	if spec.ChecksumURLTemplate == "" {
		return "", nil
	}
	sumURL := f.useEndpoint(strings.ReplaceAll(spec.ChecksumURLTemplate, "{{version}}", version))
	resp, err := f.httpClient.Get(sumURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum fetch failed: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	_, fileName := f.renderTemplates(version, runtime.GOOS, runtime.GOARCH)
	if fileName == "" {
		return "", nil
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && fields[1] == fileName {
			return fields[0], nil
		}
	}
	return "", nil
}

// useEndpoint mirrors the spec's host when the user configured a custom
// endpoint for this SDK, exactly as the concrete fetchers do.
func (f *genericFetcher) useEndpoint(raw string) string {
	spec := f.spec()
	if spec.Kind == "github-releases" {
		raw = applyGithubEndpoint(f.sm, f.def.ID, raw)
	}
	if f.sm == nil {
		return raw
	}
	custom := f.sm.Get().Endpoints[string(f.def.ID)]
	if custom == "" {
		return raw
	}
	hosts := spec.MirrorHosts
	if spec.MirrorHost != "" {
		hosts = append([]string{spec.MirrorHost}, hosts...)
	}
	for _, h := range hosts {
		raw = strings.ReplaceAll(raw, "https://"+h, custom)
	}
	return raw
}

func (f *genericFetcher) spec() BackendSpec { return f.specFor(runtime.GOOS) }

// specFor resolves the per-GOOS override, so a SDK whose Windows feed is a
// different shape is still one data entry.
func (f *genericFetcher) specFor(goos string) BackendSpec {
	ov, ok := f.def.Backend.Overrides[goos]
	if !ok {
		return f.def.Backend
	}
	// An override layers over the base spec (only the fields it names change),
	// so a per-GOOS feed URL does not repeat the whole definition.
	baseRaw, err := json.Marshal(f.def.Backend)
	if err != nil {
		return ov
	}
	ovRaw, err := json.Marshal(ov)
	if err != nil {
		return ov
	}
	var baseMap, ovMap map[string]any
	if json.Unmarshal(baseRaw, &baseMap) != nil || json.Unmarshal(ovRaw, &ovMap) != nil {
		return ov
	}
	delete(baseMap, "overrides")
	for k, v := range ovMap {
		if isZeroJSON(v) {
			continue // an override only changes the fields it names
		}
		baseMap[k] = v
	}
	merged, err := json.Marshal(baseMap)
	if err != nil {
		return ov
	}
	var out BackendSpec
	if json.Unmarshal(merged, &out) != nil {
		return ov
	}
	return out
}

func (f *genericFetcher) FetchRemoteVersions() ([]VersionInfo, error) {
	spec := f.spec()
	f.warnOnce(spec)
	if spec.Kind == "github-releases" {
		// The GitHub backend paginates through the shared mirror/token chain
		// instead of one GET on spec.URL (which it does not have).
		return f.fetchGithubReleases(spec)
	}
	resp, err := f.httpClient.Get(f.useEndpoint(spec.URL))
	if err != nil {
		return nil, fmt.Errorf("failed to fetch %s version list: %w", f.def.ID, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to fetch %s versions: HTTP %d", f.def.ID, resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read %s version list: %w", f.def.ID, err)
	}

	var versions []VersionInfo
	switch spec.Kind {
	case "json-index":
		versions, err = parseJSONIndex(spec, body, runtime.GOOS, runtime.GOARCH)
	case "json-object-index":
		versions, err = parseJSONObjectIndex(spec, body, runtime.GOOS, runtime.GOARCH)
	case "html-listing":
		versions, err = parseHTMLListing(spec, body)
	case "regex-listing":
		versions, err = parseRegexListing(spec, body)
	case "gcs-prefix-list":
		return f.fetchGCSPrefixes(spec)
	case "adoptium":
		return f.fetchAdoptium(spec)
	case "android-repository":
		return f.fetchAndroidRepository(spec)
	default:
		return nil, fmt.Errorf("sdk %s: unknown backend kind %q", f.def.ID, spec.Kind)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to parse %s version data: %w", f.def.ID, err)
	}
	kept := versions[:0]
	for _, v := range versions {
		if spec.Kind == "regex-listing" || spec.AssetArrayField != "" || spec.AssetField != "" || spec.RecordsField != "" {
			// These parsers already filled the templates (capture groups /
			// the selected nested archive); re-rendering here would clobber
			// them with placeholders this loop cannot resolve.
			v.DownloadURL = f.useEndpoint(v.DownloadURL)
			kept = append(kept, v)
			continue
		}
		if spec.URLTemplate != "" {
			url, _ := f.renderTemplates(v.Version, runtime.GOOS, runtime.GOARCH)
			if url == "" {
				// The feed lists versions for every platform; this host has no
				// archive naming for them (Node on an unmapped combo). The
				// concrete fetchers skipped those records, so keep parity.
				continue
			}
			v.DownloadURL = url
		}
		if spec.FileNameTemplate != "" {
			_, name := f.renderTemplates(v.Version, runtime.GOOS, runtime.GOARCH)
			v.FileName = name
		}
		v.DownloadURL = f.useEndpoint(v.DownloadURL)
		kept = append(kept, v)
	}
	versions = kept
	if len(versions) == 0 && spec.RecordsField != "" {
		return nil, fmt.Errorf("no %s versions found in release metadata", f.def.ID)
	}
	sort.Slice(versions, func(i, j int) bool {
		return CompareVersions(versions[i].Version, versions[j].Version) > 0
	})
	return versions, nil
}

func (f *genericFetcher) GetDownloadURL(version string) (string, string, error) {
	spec := f.spec()
	// Any mode whose URL can only be produced by reading the feed must go
	// through FetchRemoteVersions: an asset name, a capture group, an object
	// field. Templating {{version}}/{{platform}} alone cannot name the file.
	feedBacked := spec.AssetArrayField != "" || spec.AssetField != "" || spec.RecordsField != "" ||
		spec.DownloadURLField != "" || spec.Kind == "adoptium" || spec.Kind == "android-repository" ||
		spec.Kind == "regex-listing"
	if spec.URLTemplate != "" && !feedBacked {
		url, name := f.renderTemplates(version, runtime.GOOS, runtime.GOARCH)
		if url == "" {
			return "", "", fmt.Errorf("%s version %s has no archive for this platform", f.def.ID, version)
		}
		return f.useEndpoint(url), name, nil
	}
	// The URL lives in the feed (Gradle, Go, Flutter): find the record.
	versions, err := f.FetchRemoteVersions()
	if err == nil {
		for _, v := range versions {
			if v.Version == version {
				return v.DownloadURL, v.FileName, nil
			}
		}
	}
	if spec.FallbackURLTemplate != "" {
		// Older releases are sometimes pruned from the metadata; the naming
		// pattern still resolves them (Flutter).
		url := strings.ReplaceAll(spec.FallbackURLTemplate, "{{version}}", version)
		name := strings.ReplaceAll(spec.FallbackFileNameTemplate, "{{version}}", version)
		url, name = f.renderFallback(url, name, version)
		return f.useEndpoint(url), name, nil
	}
	if err != nil {
		return "", "", err
	}
	return "", "", fmt.Errorf("%s version not found: %s", f.def.DisplayName, version)
}

// renderTemplates fills {{version}}/{{platform}}/{{ext}}. Plain replacement,
// not text/template: the placeholders are a fixed vocabulary and a data file
// must not be able to execute anything.
func (f *genericFetcher) renderTemplates(version, goos, goarch string) (string, string) {
	spec := f.spec()
	platform, ext := "", ""
	if asset, ok := spec.Platforms[goos+"/"+goarch]; ok {
		platform, ext = asset.Platform, asset.Ext
	} else if len(spec.Platforms) > 0 {
		return "", ""
	}
	osName, archName := goos, goarch
	if a, ok := spec.Platforms[goos+"/"+goarch]; ok {
		if a.OS != "" {
			osName = a.OS
		}
		if a.Platform != "" {
			archName = a.Platform
		}
	}
	fill := func(t, asset string) string {
		t = strings.ReplaceAll(t, "{{version}}", version)
		t = strings.ReplaceAll(t, "{{platform}}", platform)
		t = strings.ReplaceAll(t, "{{ext}}", ext)
		t = strings.ReplaceAll(t, "{{os}}", osName)
		t = strings.ReplaceAll(t, "{{arch}}", archName)
		t = strings.ReplaceAll(t, "{{asset}}", asset)
		return t
	}
	return fill(spec.URLTemplate, ""), fill(spec.FileNameTemplate, "")
}

// parseJSONIndex turns a JSON array of records into VersionInfos per the spec.
func parseJSONIndex(spec BackendSpec, body []byte, goos, goarch string) ([]VersionInfo, error) {
	var raw []map[string]any
	if spec.RecordsField != "" {
		var doc map[string]any
		if err := json.Unmarshal(body, &doc); err != nil {
			return nil, err
		}
		arr, _ := lookupField(doc, spec.RecordsField).([]any)
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				raw = append(raw, m)
			}
		}
	} else if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	base := ""
	if spec.BaseURLField != "" {
		var doc map[string]any
		if err := json.Unmarshal(body, &doc); err == nil {
			base, _ = lookupField(doc, spec.BaseURLField).(string)
		}
	}
	return jsonIndexFromRecords(spec, raw, base, goos, goarch)
}

// parseJSONObjectIndex handles the json-object-index kind: a JSON object keyed
// by version whose values are records shaped like json-index records. Zig's
// download index is the bare form ({"0.17.1": {...}, "master": {...}}) and
// HashiCorp's index.json wraps the same map under "versions" (VersionsField).
// The key IS the version -- the record's own version field is overwritten with
// it -- and keys that cannot be a version (zig's "master") are skipped. The
// per-platform archive is then picked by the shared record rules: a nested
// array via assetArrayField/assetMatch (terraform's builds[]) or, for zig, the
// object stored under the token the platforms table names (AssetURLField).
func parseJSONObjectIndex(spec BackendSpec, body []byte, goos, goarch string) ([]VersionInfo, error) {
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, err
	}
	versions := doc
	if spec.VersionsField != "" {
		m, ok := lookupField(doc, spec.VersionsField).(map[string]any)
		if !ok {
			return nil, fmt.Errorf("field %q is not an object of versions", spec.VersionsField)
		}
		versions = m
	}
	field := spec.VersionField
	if field == "" {
		field = "version"
	}
	spec.VersionField = field // the shared record loop reads it from the spec
	keys := make([]string, 0, len(versions))
	for k := range versions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	records := make([]map[string]any, 0, len(keys))
	for _, k := range keys {
		if k == "" || k[0] < '0' || k[0] > '9' {
			continue // "master" and friends are not versions
		}
		rec, ok := versions[k].(map[string]any)
		if !ok {
			continue
		}
		rec = maps.Clone(rec)
		rec[field] = k
		records = append(records, rec)
	}
	return jsonIndexFromRecords(spec, records, "", goos, goarch)
}

// jsonIndexFromRecords is the record loop both JSON index kinds share: each
// record is filtered, its version and date read, and its download URL filled
// from whichever shape the spec names.
func jsonIndexFromRecords(spec BackendSpec, raw []map[string]any, base, goos, goarch string) ([]VersionInfo, error) {
	target := spec.Targets[goos+"/"+goarch]
	if target == "" {
		target = spec.Targets["default"]
	}
	var out []VersionInfo
	best := map[string]VersionInfo{}
	prefer := map[string]bool{}
	var order []string
	for _, rec := range raw {
		if !recordMatches(rec, spec.Require, spec.Exclude) {
			continue
		}
		ver, _ := lookupField(rec, spec.VersionField).(string)
		ver = strings.TrimPrefix(ver, spec.VersionPrefix)
		if ver == "" {
			continue
		}
		major := majorOf(ver)
		if spec.MajorField != "" {
			if mv, _ := lookupField(rec, spec.MajorField).(string); mv != "" {
				major = majorOf(mv)
			}
		}
		if spec.MinMajor > 0 && major < spec.MinMajor {
			continue
		}
		skip := false
		for _, frag := range spec.VersionSkipContains {
			if strings.Contains(strings.ToLower(ver), strings.ToLower(frag)) {
				skip = true
			}
		}
		if skip {
			continue
		}
		info := VersionInfo{Version: ver, Major: major}
		if spec.LTSEvenMajor {
			info.IsLTS = major > 0 && major%2 == 0
		}
		if spec.DateField != "" {
			d, _ := lookupField(rec, spec.DateField).(string)
			if spec.DateRFC3339 {
				if t, err := time.Parse(time.RFC3339, d); err == nil {
					d = t.Format("2006-01-02")
				}
			}
			info.ReleaseDate = d
		}
		if spec.LTSField != "" {
			if s, ok := lookupField(rec, spec.LTSField).(string); ok && s != "" {
				info.IsLTS = true
			}
		}
		if spec.DownloadURLField != "" {
			info.DownloadURL, _ = lookupField(rec, spec.DownloadURLField).(string)
		}
		if spec.AssetArrayField != "" {
			asset, ok := pickNestedAsset(rec, spec, goos, goarch)
			if !ok {
				continue
			}
			name, _ := asset[spec.AssetNameField].(string)
			info.DownloadURL = renderWithAsset(spec.URLTemplate, ver, name, goos, goarch)
			info.FileName = renderWithAsset(spec.FileNameTemplate, ver, name, goos, goarch)
		}
		if spec.AssetField != "" {
			asset, _ := lookupField(rec, spec.AssetField).(string)
			info.DownloadURL = strings.ReplaceAll(spec.URLTemplate, "{{base}}", strings.TrimRight(base, "/"))
			info.DownloadURL = strings.ReplaceAll(info.DownloadURL, "{{asset}}", asset)
			info.DownloadURL = renderWithAsset(info.DownloadURL, ver, asset, goos, goarch)
		}
		if spec.Kind == "json-object-index" && spec.AssetURLField != "" {
			// zig: the record carries one object per platform, keyed by the
			// token the platforms table names. A version without one was
			// built for other hosts only and is not offered here.
			obj, ok := platformAssetObject(rec, spec, goos, goarch)
			if !ok {
				continue
			}
			u, _ := lookupField(obj, spec.AssetURLField).(string)
			if u == "" {
				continue
			}
			segs := strings.Split(u, "/")
			info.DownloadURL = u
			info.FileName = segs[len(segs)-1]
		}
		if info.DownloadURL == "" && spec.URLTemplate != "" {
			// Records mode with a URL pattern instead of an asset field
			// (.NET's latest-sdk -> blob path).
			url, name := templateFor(spec, ver, goos, goarch)
			info.DownloadURL, info.FileName = url, name
		}
		if spec.DownloadURLSuffix != "" && !strings.HasSuffix(strings.ToLower(info.DownloadURL), strings.ToLower(spec.DownloadURLSuffix)) {
			continue
		}
		if spec.FileNameFromURL {
			segs := strings.Split(info.DownloadURL, "/")
			info.FileName = segs[len(segs)-1]
		}
		if len(spec.DedupPreferMatch) > 0 {
			match := true
			for k, want := range spec.DedupPreferMatch {
				want = strings.ReplaceAll(want, "{{target}}", target)
				if got, _ := lookupField(rec, k).(string); got != want {
					match = false
				}
			}
			if _, seen := best[ver]; !seen {
				best[ver] = info
				prefer[ver] = match
				order = append(order, ver)
			} else if match && !prefer[ver] {
				best[ver] = info
				prefer[ver] = true
			}
			continue
		}
		out = append(out, info)
	}
	for _, ver := range order {
		out = append(out, best[ver])
	}
	return out, nil
}

// recordMatches applies the equality filters. A missing field never equals a
// required value, and never equals an excluded one either.
func recordMatches(rec map[string]any, require, exclude map[string]any) bool {
	for k, want := range require {
		if !jsonEqual(rec[k], want) {
			return false
		}
	}
	for k, unwanted := range exclude {
		if jsonEqual(rec[k], unwanted) {
			return false
		}
	}
	return true
}

// jsonEqual compares a decoded JSON value with a spec value. Numbers decode as
// float64 on both sides, so equality is exact for the booleans and strings the
// specs use.
func jsonEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return fmt.Sprintf("%v", a) == fmt.Sprintf("%v", b)
}

// parseHTMLListing extracts version directories from an Apache-style page.
func parseHTMLListing(spec BackendSpec, body []byte) ([]VersionInfo, error) {
	doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	var out []VersionInfo
	doc.Find(spec.Selector).Each(func(_ int, s *goquery.Selection) {
		href := strings.TrimSuffix(s.Text(), spec.TrimSuffix)
		for _, name := range spec.ExcludeNames {
			if href == name {
				return
			}
		}
		for _, frag := range spec.ExcludeContains {
			if strings.Contains(href, frag) {
				return
			}
		}
		major := majorOf(href)
		if spec.MinMajor > 0 && major < spec.MinMajor {
			return
		}
		out = append(out, VersionInfo{Version: href, Major: major})
	})
	return out, nil
}

func majorOf(ver string) int {
	parts := strings.Split(ver, ".")
	major, _ := strconv.Atoi(parts[0])
	return major
}

// lookupField resolves a dotted path ("edition.portable.url") through a
// decoded JSON record, so a feed's nested fields are addressable from data.
func lookupField(rec map[string]any, path string) any {
	if path == "" {
		return nil
	}
	var cur any = rec
	for _, seg := range strings.Split(path, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur, ok = m[seg]
		if !ok {
			return nil
		}
	}
	return cur
}

// checksumFromJSONFeed finds the record for version in a JSON array and reads
// the dotted checksum field (Strawberry Perl's edition.portable.sha256).
func (f *genericFetcher) checksumFromJSONFeed(spec BackendSpec, version string) (string, error) {
	resp, err := f.httpClient.Get(f.useEndpoint(spec.ChecksumURL))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum fetch failed: HTTP %d", resp.StatusCode)
	}
	var raw []map[string]any
	if spec.RecordsField != "" {
		var doc map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
			return "", err
		}
		arr, _ := lookupField(doc, spec.RecordsField).([]any)
		for _, item := range arr {
			if m, ok := item.(map[string]any); ok {
				raw = append(raw, m)
			}
		}
	} else if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return "", err
	}
	target := spec.Targets[runtime.GOOS+"/"+runtime.GOARCH]
	if target == "" {
		target = spec.Targets["default"]
	}
	fallback := ""
	for _, rec := range raw {
		if v, _ := lookupField(rec, spec.VersionField).(string); v != version {
			continue
		}
		sum, _ := lookupField(rec, spec.ChecksumField).(string)
		match := true
		for k, want := range spec.DedupPreferMatch {
			want = strings.ReplaceAll(want, "{{target}}", target)
			if got, _ := lookupField(rec, k).(string); got != want {
				match = false
			}
		}
		if match || len(spec.DedupPreferMatch) == 0 {
			return sum, nil
		}
		fallback = sum
	}
	return fallback, nil
}

var warnedBackendPlatforms sync.Map

// warnOnce logs a spec's platform warning exactly once per process, the way
// the concrete PHP fetcher's atomic guard did.
func (f *genericFetcher) warnOnce(spec BackendSpec) {
	msg := spec.Warnings[runtime.GOOS+"/"+runtime.GOARCH]
	if msg == "" {
		return
	}
	key := string(f.def.ID) + "/" + runtime.GOOS + "/" + runtime.GOARCH
	if _, loaded := warnedBackendPlatforms.LoadOrStore(key, true); !loaded {
		logger.Warn("%s", msg)
	}
}

// parseRegexListing scans a raw listing body (windows.php.net's directory
// page) with a regex; the version comes from a capture group and the archive
// name/URL from templates that can reference further captures.
func parseRegexListing(spec BackendSpec, body []byte) ([]VersionInfo, error) {
	re, err := regexp.Compile(spec.Regex)
	if err != nil {
		return nil, err
	}
	group := spec.VersionGroup
	if group <= 0 {
		group = 1
	}
	seen := map[string]bool{}
	var out []VersionInfo
	for _, m := range re.FindAllStringSubmatch(string(body), -1) {
		if group >= len(m) {
			continue
		}
		ver := m[group]
		if seen[ver] {
			continue
		}
		seen[ver] = true
		fill := func(t string) string {
			t = strings.ReplaceAll(t, "{{version}}", ver)
			for i := 2; i < len(m); i++ {
				t = strings.ReplaceAll(t, fmt.Sprintf("{{g%d}}", i), m[i])
			}
			return t
		}
		out = append(out, VersionInfo{
			Version:     ver,
			Major:       majorOf(ver),
			DownloadURL: fill(spec.URLTemplate),
			FileName:    fill(spec.FileNameTemplate),
		})
	}
	return out, nil
}

// pickNestedAsset selects the per-platform archive from a record's nested
// array (go.dev's files), matching AssetMatch with {{os}}/{{arch}} filled.
func pickNestedAsset(rec map[string]any, spec BackendSpec, goos, goarch string) (map[string]any, bool) {
	arr, _ := lookupField(rec, spec.AssetArrayField).([]any)
	for _, item := range arr {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		match := true
		for k, want := range spec.AssetMatch {
			want = strings.ReplaceAll(want, "{{os}}", goos)
			want = strings.ReplaceAll(want, "{{arch}}", goarch)
			if got, _ := m[k].(string); got != want {
				match = false
				break
			}
		}
		if match {
			return m, true
		}
	}
	return nil, false
}

// platformAssetObject returns the per-platform object a json-object-index
// record stores under the token the platforms table names for this host
// (zig: record["x86_64-linux"] is {tarball, shasum, size}).
func platformAssetObject(rec map[string]any, spec BackendSpec, goos, goarch string) (map[string]any, bool) {
	a, ok := spec.Platforms[goos+"/"+goarch]
	if !ok || a.Platform == "" {
		return nil, false
	}
	obj, ok := rec[a.Platform].(map[string]any)
	return obj, ok
}

// renderWithAsset fills a template including the selected archive name.
func renderWithAsset(tmpl, version, asset, goos, goarch string) string {
	tmpl = strings.ReplaceAll(tmpl, "{{version}}", version)
	tmpl = strings.ReplaceAll(tmpl, "{{asset}}", asset)
	tmpl = strings.ReplaceAll(tmpl, "{{os}}", goos)
	tmpl = strings.ReplaceAll(tmpl, "{{arch}}", goarch)
	return tmpl
}

// checksumFromObjectIndex reads the sha256 off the per-platform object of a
// json-object-index record (zig's "shasum"). The document is fetched again --
// it is the only place the value exists, and checksum verification runs after
// the download, long after the version list was cached.
func (f *genericFetcher) checksumFromObjectIndex(spec BackendSpec, version string) (string, error) {
	resp, err := f.httpClient.Get(f.useEndpoint(spec.URL))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum fetch failed: HTTP %d", resp.StatusCode)
	}
	var doc map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return "", err
	}
	versions := doc
	if spec.VersionsField != "" {
		versions, _ = lookupField(doc, spec.VersionsField).(map[string]any)
	}
	rec, ok := versions[version].(map[string]any)
	if !ok {
		return "", nil
	}
	obj, ok := platformAssetObject(rec, spec, runtime.GOOS, runtime.GOARCH)
	if !ok {
		return "", nil
	}
	sum, _ := lookupField(obj, spec.AssetChecksumField).(string)
	return sum, nil
}

// checksumFromNestedAsset reads the sha256 off the selected per-platform
// archive in the feed (go.dev publishes one per file).
func (f *genericFetcher) checksumFromNestedAsset(spec BackendSpec, version string) (string, error) {
	resp, err := f.httpClient.Get(f.useEndpoint(spec.URL))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum fetch failed: HTTP %d", resp.StatusCode)
	}
	var raw []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return "", err
	}
	for _, rec := range raw {
		ver, _ := lookupField(rec, spec.VersionField).(string)
		ver = strings.TrimPrefix(ver, spec.VersionPrefix)
		if ver != version {
			continue
		}
		asset, ok := pickNestedAsset(rec, spec, runtime.GOOS, runtime.GOARCH)
		if !ok {
			return "", nil
		}
		sum, _ := asset[spec.AssetChecksumField].(string)
		return sum, nil
	}
	return "", nil
}

// renderFallback fills the platform tokens in a fallback URL/name pair.
func (f *genericFetcher) renderFallback(url, name, version string) (string, string) {
	platform, ext, osName := "", "", runtime.GOOS
	if a, ok := f.spec().Platforms[runtime.GOOS+"/"+runtime.GOARCH]; ok {
		platform, ext = a.Platform, a.Ext
		if a.OS != "" {
			osName = a.OS
		}
	}
	fill := func(t string) string {
		t = strings.ReplaceAll(t, "{{version}}", version)
		t = strings.ReplaceAll(t, "{{platform}}", platform)
		t = strings.ReplaceAll(t, "{{ext}}", ext)
		t = strings.ReplaceAll(t, "{{os}}", osName)
		return t
	}
	return fill(url), fill(name)
}

// isZeroJSON reports whether a decoded override value is the zero value, so
// merging leaves the base field alone (BackendSpec marshals empty strings and
// false bools without omitempty).
func isZeroJSON(v any) bool {
	switch t := v.(type) {
	case nil:
		return true
	case string:
		return t == ""
	case bool:
		return !t
	case float64:
		return t == 0
	case map[string]any:
		return len(t) == 0
	case []any:
		return len(t) == 0
	}
	return false
}

// templateFor renders URLTemplate/FileNameTemplate with every token the data
// can use (version, platform, ext, os, arch), without a parser's asset name.
func templateFor(spec BackendSpec, version, goos, goarch string) (string, string) {
	platform, ext, osName, archName := "", "", goos, goarch
	if a, ok := spec.Platforms[goos+"/"+goarch]; ok {
		platform, ext = a.Platform, a.Ext
		if a.OS != "" {
			osName = a.OS
		}
		if a.Platform != "" {
			archName = a.Platform
		}
	}
	fill := func(t string) string {
		t = strings.ReplaceAll(t, "{{version}}", version)
		t = strings.ReplaceAll(t, "{{platform}}", platform)
		t = strings.ReplaceAll(t, "{{ext}}", ext)
		t = strings.ReplaceAll(t, "{{os}}", osName)
		t = strings.ReplaceAll(t, "{{arch}}", archName)
		return t
	}
	return fill(spec.URLTemplate), fill(spec.FileNameTemplate)
}
