package sdk

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"svc/internal/config"
)

// TestEmbeddedRegistryParses is the test that makes DefaultCatalog's panic
// unreachable in practice: the file compiled into every binary is parsed here,
// on every run, on all three CI operating systems.
func TestEmbeddedRegistryParses(t *testing.T) {
	c := DefaultCatalog()
	if len(c.Order()) != 33 {
		t.Errorf("the registry holds %d SDKs, want the 33 this release ships", len(c.Order()))
	}
	for _, id := range c.Order() {
		def, ok := c.Definition(id)
		if !ok {
			t.Fatalf("%q is in the order but has no definition", id)
		}
		if def.ID != id {
			t.Errorf("%q: definition carries ID %q", id, def.ID)
		}
		if err := validateDefinition(def); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
}

// TestCatalogOrderIsTheCategoryConcatenation pins the one ordering: there is no
// second list to keep in sync, so a category edit reorders the CLI, the store
// scan and the sidebar together.
func TestCatalogOrderIsTheCategoryConcatenation(t *testing.T) {
	c := DefaultCatalog()
	var want []SdkType
	for _, cat := range c.Categories() {
		want = append(want, cat.Sdks...)
	}
	if !slices.Equal(c.Order(), want) {
		t.Errorf("Order() = %v, want the category concatenation %v", c.Order(), want)
	}
	if !slices.Equal(c.Order(), AllSdkTypes()) {
		t.Errorf("AllSdkTypes() = %v, want the registry order %v", AllSdkTypes(), c.Order())
	}
}

// registryDoc builds a well-formed one-SDK document. The bad-document cases
// below each break exactly one thing about it, so a failure names the rule that
// was supposed to catch it rather than the first rule the parser happens to
// reach.
func registryDoc() map[string]any {
	return map[string]any{
		"categories": []any{map[string]any{"key": "runtime", "sdks": []any{"a"}}},
		"sdks": map[string]any{
			"a": map[string]any{
				"displayName": "A",
				"color":       "#123abc",
				"endpoint":    "https://a.example",
				"layout": map[string]any{
					"binDirs":     map[string]any{"default": []any{"bin"}},
					"env":         map[string]any{},
					"verify":      map[string]any{"default": map[string]any{"command": "a", "args": []any{"--version"}}},
					"stripTopDir": map[string]any{"default": true},
				},
			},
		},
		"mirrors": map[string]any{"a.example": "https://mirror.example"},
	}
}

func sdkEntry(doc map[string]any) map[string]any {
	return doc["sdks"].(map[string]any)["a"].(map[string]any)
}

func layoutEntry(doc map[string]any) map[string]any {
	return sdkEntry(doc)["layout"].(map[string]any)
}

func TestLoadCatalogRejectsBadDocuments(t *testing.T) {
	for _, c := range []struct {
		name   string
		break_ func(doc map[string]any)
		want   string
	}{
		{"no categories", func(d map[string]any) { d["categories"] = []any{} }, "no categories"},
		{"no SDKs", func(d map[string]any) { d["sdks"] = map[string]any{} }, "no SDKs"},
		{"empty category key", func(d map[string]any) {
			d["categories"].([]any)[0].(map[string]any)["key"] = ""
		}, "empty key"},
		{"duplicate category", func(d map[string]any) {
			d["categories"] = append(d["categories"].([]any), d["categories"].([]any)[0])
		}, "duplicate category"},
		{"empty category", func(d map[string]any) {
			d["categories"].([]any)[0].(map[string]any)["sdks"] = []any{}
		}, "is empty"},
		{"category names an unknown SDK", func(d map[string]any) {
			d["categories"].([]any)[0].(map[string]any)["sdks"] = []any{"ghost"}
		}, "no definition"},
		{"SDK in two categories", func(d map[string]any) {
			d["categories"] = append(d["categories"].([]any), map[string]any{"key": "build", "sdks": []any{"a"}})
		}, "both category"},
		{"defined but uncategorised", func(d map[string]any) {
			d["sdks"].(map[string]any)["b"] = sdkEntry(d)
		}, "no category"},
		{"no display name", func(d map[string]any) { delete(sdkEntry(d), "displayName") }, "no display name"},
		{"three-digit colour", func(d map[string]any) { sdkEntry(d)["color"] = "#abc" }, "want #rrggbb"},
		{"named colour", func(d map[string]any) { sdkEntry(d)["color"] = "green" }, "want #rrggbb"},
		{"non-hex colour", func(d map[string]any) { sdkEntry(d)["color"] = "#12345g" }, "want #rrggbb"},
		{"endpoint without https", func(d map[string]any) { sdkEntry(d)["endpoint"] = "http://a" }, "want an https URL"},
		{"no bin directories", func(d map[string]any) { delete(layoutEntry(d), "binDirs") }, "no bin directories"},
		{"no default bin directories", func(d map[string]any) {
			layoutEntry(d)["binDirs"] = map[string]any{"windows": []any{""}}
		}, "no default bin directories"},
		{"no default verify", func(d map[string]any) {
			layoutEntry(d)["verify"] = map[string]any{"windows": map[string]any{"command": "a"}}
		}, "no default verify command"},
		{"empty verify command", func(d map[string]any) {
			layoutEntry(d)["verify"].(map[string]any)["default"].(map[string]any)["command"] = ""
		}, "no default verify command"},
		{"no default stripTopDir", func(d map[string]any) {
			layoutEntry(d)["stripTopDir"] = map[string]any{"windows": true}
		}, "no default stripTopDir"},
		{"unknown platform", func(d map[string]any) {
			layoutEntry(d)["binDirs"].(map[string]any)["window"] = []string{""}
		}, `unknown platform "window"`},
		{"mirror key is a URL", func(d map[string]any) {
			d["mirrors"] = map[string]any{"https://a/x": "https://m.example"}
		}, "not a hostname"},
		{"supportedPlatforms names an unknown combo", func(d map[string]any) {
			sdkEntry(d)["supportedPlatforms"] = []any{"linux/mips"}
		}, "supportedPlatforms entry"},
		{"prerequisite is not a defined SDK", func(d map[string]any) {
			sdkEntry(d)["prerequisites"] = []any{"ghost"}
		}, "not a defined SDK"},
		{"prerequisite is the SDK itself", func(d map[string]any) {
			sdkEntry(d)["prerequisites"] = []any{"a"}
		}, "itself as a prerequisite"},
		{"mirror without https", func(d map[string]any) {
			d["mirrors"] = map[string]any{"a.example": "http://m.example"}
		}, "must be an https URL"},
	} {
		t.Run(c.name, func(t *testing.T) {
			doc := registryDoc()
			c.break_(doc)
			raw, err := json.Marshal(doc)
			if err != nil {
				t.Fatalf("marshal the case: %v", err)
			}
			_, err = LoadCatalog(raw)
			if err == nil {
				t.Fatalf("LoadCatalog accepted a document with %s", c.name)
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %q, want it to mention %q", err, c.want)
			}
		})
	}

	t.Run("not JSON", func(t *testing.T) {
		if _, err := LoadCatalog([]byte(`{`)); err == nil || !strings.Contains(err.Error(), "parse the registry") {
			t.Errorf("error = %v, want a parse failure", err)
		}
	})
	t.Run("well-formed", func(t *testing.T) {
		raw, err := json.Marshal(registryDoc())
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		if _, err := LoadCatalog(raw); err != nil {
			t.Fatalf("the well-formed document was rejected: %v", err)
		}
	})
}

// TestCatalogAccessorsReturnCopies is what makes a Catalog safe to share: a
// caller that sorts or edits what it got back must not reach the shared state.
func TestCatalogAccessorsReturnCopies(t *testing.T) {
	c := DefaultCatalog()

	order := c.Order()
	order[0] = "tampered"
	if c.Order()[0] == "tampered" {
		t.Error("Order() handed out the shared slice")
	}

	cats := c.Categories()
	cats[0].Sdks[0] = "tampered"
	if c.Categories()[0].Sdks[0] == "tampered" {
		t.Error("Categories() handed out the shared SDK slice")
	}

	mirrors := c.Mirrors()
	for k := range mirrors {
		delete(mirrors, k)
	}
	if len(c.Mirrors()) == 0 {
		t.Error("Mirrors() handed out the shared map")
	}
}

func TestDisplayNameFallsBackToTheIdentifier(t *testing.T) {
	c := DefaultCatalog()
	if got := c.DisplayName(NodeJS); got != "Node.js" {
		t.Errorf("DisplayName(nodejs) = %q, want Node.js", got)
	}
	if got := c.DisplayName(SdkType("not-an-sdk")); got != "not-an-sdk" {
		t.Errorf("an unknown type printed %q, want the identifier back", got)
	}
	if got := SdkDisplayName(SdkType("not-an-sdk")); got != "not-an-sdk" {
		t.Errorf("SdkDisplayName of an unknown type = %q, want the identifier back", got)
	}
}

// TestEverySdkConstantHasACatalogEntry is the drift guard in the direction that
// matters: a typed identifier the code uses must exist in the data.
//
// The reverse is deliberately NOT asserted. Adding an SDK by editing
// registry.json alone is the point of this file; requiring a Go constant for
// every entry would put the Go edit back on the critical path.
func TestEverySdkConstantHasACatalogEntry(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "types.go", nil, 0)
	if err != nil {
		t.Fatalf("parse types.go: %v", err)
	}
	c := DefaultCatalog()
	found := 0
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok || len(spec.Values) != 1 {
			return true
		}
		ident, ok := spec.Type.(*ast.Ident)
		if !ok || ident.Name != "SdkType" {
			return true
		}
		lit, ok := spec.Values[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		id := SdkType(strings.Trim(lit.Value, `"`))
		found++
		if _, ok := c.Definition(id); !ok {
			t.Errorf("types.go declares SdkType %q but registry.json has no entry for it", id)
		}
		return true
	})
	if found < 33 {
		t.Fatalf("found %d SdkType constants, far fewer than this repo ships; the walk is probably broken", found)
	}
}

// TestRegistryMatchesTheFetcherRegistry is the other half: every SDK the data
// describes must have a fetcher, and the registry must enumerate them in the
// data's order. A definition without a fetcher would list an SDK the app cannot
// install.
func TestRegistryMatchesTheFetcherRegistry(t *testing.T) {
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatalf("config: %v", err)
	}
	home := t.TempDir()
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(filepath.Join(home, ".svc"))

	registry := NewRegistry(cfg, nil)
	var got []SdkType
	for _, f := range registry.All() {
		got = append(got, f.Type())
	}
	if !slices.Equal(got, DefaultCatalog().Order()) {
		t.Errorf("the fetcher registry enumerates %v, want the catalog order %v", got, DefaultCatalog().Order())
	}
}

func TestDefaultEndpointsAndMirrorsComeFromTheRegistry(t *testing.T) {
	c := DefaultCatalog()
	endpoints := DefaultEndpoints()
	order := c.Order()
	if len(endpoints) != len(order) {
		t.Fatalf("DefaultEndpoints() returned %d rows for %d SDKs", len(endpoints), len(order))
	}
	for i, row := range endpoints {
		def, _ := c.Definition(order[i])
		if row.SdkType != string(def.ID) || row.DisplayName != def.DisplayName || row.DefaultEndpoint != def.Endpoint {
			t.Errorf("row %d = %+v, want the registry's %+v", i, row, def)
		}
	}
	for host, mirror := range ChinaMirrors() {
		if got := c.Mirrors()[host]; got != mirror {
			t.Errorf("ChinaMirrors()[%q] = %q, want the registry's %q", host, mirror, got)
		}
	}
	if len(ChinaMirrors()) != len(c.Mirrors()) {
		t.Error("ChinaMirrors() and the registry disagree about how many mirrors there are")
	}
}

// TestFrontendDerivesItsSdkMapsFromTheRegistry is the guard that keeps the two
// shells reading one file. It fails if constants/sdk.ts goes back to declaring
// its own colours, names or categories -- the duplication this change removed.
func TestFrontendDerivesItsSdkMapsFromTheRegistry(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "frontend", "src", "constants", "sdk.ts"))
	if err != nil {
		t.Fatalf("read the frontend SDK constants: %v", err)
	}
	src := string(raw)
	if !strings.Contains(src, "internal/sdk/registry.json") {
		t.Fatal("constants/sdk.ts no longer imports internal/sdk/registry.json; the two shells have drifted apart")
	}
	for _, want := range []string{"registry.sdks", "registry.categories"} {
		if !strings.Contains(src, want) {
			t.Errorf("constants/sdk.ts does not derive from %s", want)
		}
	}
	// A literal colour or a quoted display name in a map would be a second
	// source of truth. The external-manager labels are the one exception: they
	// name other projects' binaries and have no registry entry.
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if strings.Contains(trimmed, "'#") || strings.Contains(trimmed, `"#`) {
			t.Errorf("constants/sdk.ts declares a literal colour again: %s", trimmed)
		}
	}
	for _, name := range []string{"Node.js", "'.NET'", "'JDK'"} {
		if strings.Contains(src, name) {
			t.Errorf("constants/sdk.ts declares the display name %s again", name)
		}
	}
}
