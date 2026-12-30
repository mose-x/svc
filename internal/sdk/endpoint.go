package sdk

// EndpointInfo describes an SDK download endpoint
type EndpointInfo struct {
	SdkType         string `json:"sdkType"`
	DisplayName     string `json:"displayName"`
	DefaultEndpoint string `json:"defaultEndpoint"`
}

// DefaultEndpoints returns the default endpoints of all SDKs, in registry
// order. The endpoints themselves live in registry.json, next to the names and
// colours they belong to, so adding an SDK is one edit in one file.
func DefaultEndpoints() []EndpointInfo {
	catalog := DefaultCatalog()
	order := catalog.Order()
	out := make([]EndpointInfo, 0, len(order))
	for _, t := range order {
		def, ok := catalog.Definition(t)
		if !ok {
			continue
		}
		out = append(out, EndpointInfo{
			SdkType:         string(t),
			DisplayName:     def.DisplayName,
			DefaultEndpoint: def.Endpoint,
		})
	}
	return out
}

// ChinaMirrors returns the built-in China mirror mappings for Google-backed
// download domains, from the registry. This is data-only: nothing is rewritten
// automatically. Users can configure a mirror via the settings Endpoints map /
// useEndpoint, and a one-click switch UI is a follow-up.
//
// Keys are the original hostnames; values are the mirror hostnames. The
// Android (dl.google.com) mirror also carries a path prefix, since TUNA
// serves Android repository files under /android/repository rather than
// mirroring the host root.
func ChinaMirrors() map[string]string {
	return DefaultCatalog().Mirrors()
}
