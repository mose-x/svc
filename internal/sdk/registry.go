package sdk

import (
	"svc/internal/config"
)

// Registry holds all SDK fetchers
type Registry struct {
	fetchers map[SdkType]VersionFetcher
}

// NewRegistry creates and registers all SDK fetchers.
//
// The walk is over the registry data, not a hardcoded constructor list: an
// entry carrying a `backend` block is served by the generic fetcher, so adding
// an SDK is a data edit with no Go involved. The entries whose fetch logic is
// still Go (GitHub releases, GCS, XML, TOML shapes) are looked up in
// concreteFetchers below.
func NewRegistry(cfg *config.Config, sm *config.SettingsManager) *Registry {
	return newRegistryFromCatalog(cfg, sm, DefaultCatalog())
}

// newRegistryFromCatalog is NewRegistry over an explicit catalog, so a test can
// prove that a catalog entry with a backend needs no Go constructor.
func newRegistryFromCatalog(cfg *config.Config, sm *config.SettingsManager, catalog *Catalog) *Registry {
	r := &Registry{
		fetchers: make(map[SdkType]VersionFetcher),
	}
	for _, id := range catalog.Order() {
		def, ok := catalog.Definition(id)
		if ok && def.Backend.Kind != "" {
			r.Register(newGenericFetcher(cfg, sm, def))
			continue
		}
		if ctor := concreteFetchers[id]; ctor != nil {
			r.Register(ctor(cfg, sm))
		}
	}
	return r
}

// concreteFetchers lists the SDKs whose remote-list parsing is still Go. Each
// one leaves this map when its backend kind lands in backend.go; the map is
// the honest inventory of what is not data-driven yet.
var concreteFetchers = map[SdkType]func(*config.Config, *config.SettingsManager) VersionFetcher{
	Gradle:  func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewGradleFetcher(c, s) },
	Maven:   func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewMavenFetcher(c, s) },
	NodeJS:  func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewNodejsFetcher(c, s) },
	JDK:     func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewJdkFetcher(c, s) },
	Golang:  func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewGolangFetcher(c, s) },
	Python:  func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewPythonFetcher(c, s) },
	Rust:    func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewRustFetcher(c, s) },
	Ruby:    func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewRubyFetcher(c, s) },
	DotNet:  func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewDotNetFetcher(c, s) },
	PHP:     func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewPHPFetcher(c, s) },
	Perl:    func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewPerlFetcher(c, s) },
	Flutter: func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewFlutterFetcher(c, s) },
	Android: func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewAndroidFetcher(c, s) },
	Dart:    func(c *config.Config, s *config.SettingsManager) VersionFetcher { return NewDartFetcher(c, s) },
}

// Register registers an SDK fetcher
func (r *Registry) Register(f VersionFetcher) {
	r.fetchers[f.Type()] = f
}

// Get returns the fetcher for the specified SDK
func (r *Registry) Get(t SdkType) VersionFetcher {
	return r.fetchers[t]
}

// All returns all SDK fetchers (in order)
func (r *Registry) All() []VersionFetcher {
	types := AllSdkTypes()
	result := make([]VersionFetcher, 0, len(types))
	for _, t := range types {
		if f, ok := r.fetchers[t]; ok {
			result = append(result, f)
		}
	}
	return result
}
