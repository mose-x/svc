package sdk

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// registry.json is the single source of truth for what an SDK *is*: its
// identifier, the name a human reads, its identity colour, the category it is
// grouped under and the endpoint its versions come from. Both shells read this
// one file -- the Go side through the embed below, the frontend through
// frontend/src/constants/sdk.ts, which derives its maps from the same JSON --
// exactly as both read frontend/src/i18n/*.json for wording.
//
// The file lives here rather than under frontend/ because these are backend
// domain facts, not UI wording: a fetcher needs its endpoint before any window
// exists. Embedding it in the package that owns it also means no initialization
// order to get wrong -- the catalog is compiled in, not handed in.
//
// What is deliberately NOT here yet: the per-SDK install layout (bin dirs, extra
// env vars, the verify command, archive stripping) and the global tool
// directories. Those still live in the fetchers and in shimmanager; moving them
// is the next step, and the guards in catalog_test.go are written so that step
// cannot silently leave a fetcher behind.
//
//go:embed registry.json
var registryJSON []byte

// Definition is the declarative description of one SDK.
type Definition struct {
	// ID is the identifier the store, the shims and the CLI all key on. It is
	// the JSON object key, not a field, so it cannot disagree with it.
	ID SdkType `json:"-"`
	// DisplayName is what a human reads. It is language-neutral by design:
	// "Node.js" and ".NET" are names, not sentences, and translating them would
	// make the CLI's display-name resolution language-dependent.
	DisplayName string `json:"displayName"`
	// Color is the SDK's identity colour, #rrggbb. The frontend appends its own
	// alpha suffix at call sites, so the six-digit form is the contract.
	Color string `json:"color"`
	// Endpoint is the default download endpoint, scheme and host only.
	Endpoint string `json:"endpoint"`
	// Layout is where the SDK's commands live after extraction and how an
	// install is verified. See layout.go.
	Layout Layout `json:"layout"`
	// GlobalToolDirs are the user-global tool directories this SDK's own
	// installers write into, outside the version tree. See layout.go.
	GlobalToolDirs []GlobalToolDir `json:"globalToolDirs,omitempty"`
	// Backend, when present, describes how the version list is fetched and
	// the download URL built, so the SDK needs no Go fetcher. See backend.go.
	Backend BackendSpec `json:"backend,omitempty"`
	// SupportedPlatforms lists the "goos/goarch" combos this SDK ships
	// prebuilt binaries for, using the AllPlatforms vocabulary. Empty means
	// every platform svc builds for; Protocol Buffers is the one entry that
	// needs the list today (no windows/arm64 build).
	SupportedPlatforms []string `json:"supportedPlatforms,omitempty"`
	// Prerequisites names SDKs that must already be installed (or present on
	// PATH) before this one can run: sbt and Kotlin are JVM launchers and
	// need a jdk. Checked by InstallSdk, which refuses with the need-sdk
	// marker rather than leaving a tool on PATH that cannot start.
	Prerequisites []SdkType `json:"prerequisites,omitempty"`
	// RawBinary marks a download that IS the executable rather than an
	// archive to unpack (kubectl): InstallSdk places the file in the version
	// directory instead of extracting it.
	RawBinary bool `json:"rawBinary,omitempty"`
}

// AllPlatforms is the vocabulary SupportedPlatforms entries are checked
// against: the six goos/goarch combos svc ships prebuilt binaries for.
var AllPlatforms = []string{
	"linux/amd64", "linux/arm64",
	"darwin/amd64", "darwin/arm64",
	"windows/amd64", "windows/arm64",
}

// PlatformSupported reports whether goos/goarch is in platforms. An empty
// list means the SDK ships for every platform, which is what every SDK but
// Protocol Buffers does today.
func PlatformSupported(platforms []string, goos, goarch string) bool {
	if len(platforms) == 0 {
		return true
	}
	return slices.Contains(platforms, goos+"/"+goarch)
}

// Category groups SDKs for display. The concatenation of the categories' SDK
// lists IS the display order -- there is no second ordering to keep in sync.
type Category struct {
	Key  string    `json:"key"`
	Sdks []SdkType `json:"sdks"`
}

// Catalog is a parsed, validated registry. It is read-only once built and safe
// for concurrent use; the accessors return copies so a caller cannot edit the
// shared state through them.
type Catalog struct {
	categories []Category
	defs       map[SdkType]Definition
	order      []SdkType
	mirrors    map[string]string
}

// registryDocument is the on-disk shape.
type registryDocument struct {
	Categories []Category            `json:"categories"`
	Sdks       map[string]Definition `json:"sdks"`
	Mirrors    map[string]string     `json:"mirrors"`
}

// LoadCatalog parses and validates raw registry JSON. Every failure is a
// description of the offending entry, because this file is edited by hand when
// an SDK is added and a bare "invalid catalog" would send the author hunting.
func LoadCatalog(raw []byte) (*Catalog, error) {
	var doc registryDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("sdk: parse the registry: %w", err)
	}
	if len(doc.Categories) == 0 {
		return nil, fmt.Errorf("sdk: the registry has no categories")
	}
	if len(doc.Sdks) == 0 {
		return nil, fmt.Errorf("sdk: the registry has no SDKs")
	}

	c := &Catalog{
		defs:    make(map[SdkType]Definition, len(doc.Sdks)),
		mirrors: make(map[string]string, len(doc.Mirrors)),
	}
	seenCategory := make(map[string]bool, len(doc.Categories))
	seenSdk := make(map[SdkType]string, len(doc.Sdks))
	for _, cat := range doc.Categories {
		if cat.Key == "" {
			return nil, fmt.Errorf("sdk: a category has an empty key")
		}
		if seenCategory[cat.Key] {
			return nil, fmt.Errorf("sdk: duplicate category %q", cat.Key)
		}
		seenCategory[cat.Key] = true
		if len(cat.Sdks) == 0 {
			return nil, fmt.Errorf("sdk: category %q is empty", cat.Key)
		}
		for _, id := range cat.Sdks {
			if id == "" {
				return nil, fmt.Errorf("sdk: category %q lists an empty identifier", cat.Key)
			}
			if other, ok := seenSdk[id]; ok {
				return nil, fmt.Errorf("sdk: %q is in both category %q and %q", id, other, cat.Key)
			}
			seenSdk[id] = cat.Key
			def, ok := doc.Sdks[string(id)]
			if !ok {
				return nil, fmt.Errorf("sdk: category %q lists %q, which has no definition", cat.Key, id)
			}
			def.ID = id
			if err := validateDefinition(def); err != nil {
				return nil, err
			}
			if err := validateLayout(def.ID, def.Layout); err != nil {
				return nil, err
			}
			if err := validateBackend(def.ID, def.Backend); err != nil {
				return nil, err
			}
			for _, dir := range def.GlobalToolDirs {
				if dir.Fallback == "" || dir.Suffix == "" || dir.Windows == "" {
					return nil, fmt.Errorf("sdk: %q has an incomplete global tool directory %+v", def.ID, dir)
				}
			}
			c.defs[id] = def
			c.order = append(c.order, id)
		}
		c.categories = append(c.categories, Category{Key: cat.Key, Sdks: slices.Clone(cat.Sdks)})
	}
	for id := range doc.Sdks {
		if _, ok := seenSdk[SdkType(id)]; !ok {
			return nil, fmt.Errorf("sdk: %q is defined but belongs to no category", id)
		}
	}
	// Prerequisites are checked after every definition is in, so the order
	// the categories happen to list them in cannot decide validity.
	for _, id := range c.order {
		for _, dep := range c.defs[id].Prerequisites {
			if dep == id {
				return nil, fmt.Errorf("sdk: %q lists itself as a prerequisite", id)
			}
			if _, ok := c.defs[dep]; !ok {
				return nil, fmt.Errorf("sdk: %q requires %q, which is not a defined SDK", id, dep)
			}
		}
	}
	for host, mirror := range doc.Mirrors {
		if host == "" || strings.ContainsAny(host, "/ ") {
			return nil, fmt.Errorf("sdk: mirror key %q is not a hostname", host)
		}
		if !strings.HasPrefix(mirror, "https://") {
			return nil, fmt.Errorf("sdk: mirror for %q must be an https URL, got %q", host, mirror)
		}
		c.mirrors[host] = mirror
	}
	return c, nil
}

func validateDefinition(def Definition) error {
	if def.DisplayName == "" {
		return fmt.Errorf("sdk: %q has no display name", def.ID)
	}
	if !isHexColor(def.Color) {
		return fmt.Errorf("sdk: %q has colour %q, want #rrggbb", def.ID, def.Color)
	}
	if !strings.HasPrefix(def.Endpoint, "https://") || strings.Contains(def.Endpoint, " ") {
		return fmt.Errorf("sdk: %q has endpoint %q, want an https URL", def.ID, def.Endpoint)
	}
	for _, p := range def.SupportedPlatforms {
		if !slices.Contains(AllPlatforms, p) {
			return fmt.Errorf("sdk: %q lists supportedPlatforms entry %q, want one of %v", def.ID, p, AllPlatforms)
		}
	}
	return nil
}

// isHexColor reports whether s is #rrggbb. The frontend appends a two-digit
// alpha to this value, so a three-digit or named colour would produce a
// silently wrong chip background rather than an error.
func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

var defaultCatalog = sync.OnceValues(func() (*Catalog, error) {
	return LoadCatalog(registryJSON)
})

// DefaultCatalog returns the registry compiled into this binary. A malformed
// embedded file is a build-time defect, not a runtime condition: catalog_test.go
// parses it on every run, so it fails in CI long before a user could reach this
// panic.
func DefaultCatalog() *Catalog {
	c, err := defaultCatalog()
	if err != nil {
		panic("sdk: the embedded registry is invalid: " + err.Error())
	}
	return c
}

// Order lists every SDK in display order.
func (c *Catalog) Order() []SdkType { return slices.Clone(c.order) }

// Categories lists the display groups, in order.
func (c *Catalog) Categories() []Category {
	out := slices.Clone(c.categories)
	for i := range out {
		out[i].Sdks = slices.Clone(out[i].Sdks)
	}
	return out
}

// Definition returns one SDK's description.
func (c *Catalog) Definition(t SdkType) (Definition, bool) {
	def, ok := c.defs[t]
	return def, ok
}

// DisplayName is the name a human reads, falling back to the identifier for a
// type the registry does not know -- the same fallback the switch this replaced
// had, so an unregistered type still prints something rather than nothing.
func (c *Catalog) DisplayName(t SdkType) string {
	if def, ok := c.defs[t]; ok {
		return def.DisplayName
	}
	return string(t)
}

// Mirrors maps a download hostname to its China mirror. Data only: nothing is
// rewritten automatically.
func (c *Catalog) Mirrors() map[string]string { return maps.Clone(c.mirrors) }

// validateBackend checks a declarative fetch spec. An empty spec is fine (the
// SDK still has a Go fetcher); a present one must be complete enough to run.
func validateBackend(id SdkType, b BackendSpec) error {
	if b.Kind == "" {
		return nil
	}
	switch b.Kind {
	case "json-index", "html-listing":
	case "json-object-index":
		if b.URL == "" {
			return fmt.Errorf("sdk: %q json-object-index backend has no url", id)
		}
		// zig names the per-platform object through platforms + assetUrlField;
		// terraform picks a builds[] entry through assetArrayField/assetMatch.
		if b.AssetURLField == "" && b.AssetArrayField == "" && b.URLTemplate == "" {
			return fmt.Errorf("sdk: %q json-object-index backend needs assetUrlField, assetArrayField or urlTemplate", id)
		}
		return nil
	case "regex-listing":
		if b.Regex == "" {
			return fmt.Errorf("sdk: %q regex-listing backend has no regex", id)
		}
	case "gcs-prefix-list":
		if b.URLTemplate == "" {
			return fmt.Errorf("sdk: %q gcs-prefix-list backend has no urlTemplate", id)
		}
	case "adoptium":
		if b.URL == "" || b.MajorURLTemplate == "" {
			return fmt.Errorf("sdk: %q adoptium backend needs url and majorURLTemplate", id)
		}
		return nil
	case "android-repository":
		if b.URL == "" || b.PathPrefix == "" || b.URLPrefix == "" {
			return fmt.Errorf("sdk: %q android-repository backend needs url, pathPrefix and urlPrefix", id)
		}
		return nil
	case "github-releases":
		if b.Repos["default"] == "" {
			return fmt.Errorf("sdk: %q github backend has no default repo", id)
		}
		for _, ov := range b.Overrides {
			if err := validateBackend(id, ov); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("sdk: %q has unknown backend kind %q", id, b.Kind)
	}
	if b.URL == "" {
		return fmt.Errorf("sdk: %q backend has no url", id)
	}
	if b.URLTemplate == "" && b.DownloadURLField == "" {
		return fmt.Errorf("sdk: %q backend needs urlTemplate or downloadUrlField", id)
	}
	if b.Kind == "json-index" && b.VersionField == "" {
		return fmt.Errorf("sdk: %q json-index backend has no versionField", id)
	}
	if b.Kind == "html-listing" && b.Selector == "" {
		return fmt.Errorf("sdk: %q html-listing backend has no selector", id)
	}
	return nil
}

// SupportedPlatforms lists the "goos/goarch" combos t ships prebuilt binaries
// for; nil means every platform svc builds for.
func (c *Catalog) SupportedPlatforms(t SdkType) []string {
	def, ok := c.defs[t]
	if !ok {
		return nil
	}
	return slices.Clone(def.SupportedPlatforms)
}

// Prerequisites names the SDKs t needs installed before it can run; nil means
// none.
func (c *Catalog) Prerequisites(t SdkType) []SdkType {
	def, ok := c.defs[t]
	if !ok {
		return nil
	}
	return slices.Clone(def.Prerequisites)
}

// RawBinary reports whether t's download is the executable itself rather than
// an archive (kubectl).
func (c *Catalog) RawBinary(t SdkType) bool {
	return c.defs[t].RawBinary
}
