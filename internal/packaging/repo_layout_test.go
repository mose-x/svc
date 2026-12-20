package packaging

import (
	"os"
	"slices"
	"strings"
	"testing"
)

// TestRootPackageOnlyHoldsEntryAndEmbedGlue pins the repo layout rule from
// AGENTS.md: the root package is entry wiring plus go:embed glue, nothing else.
// An embed can only reach files inside its own directory tree, and frontend/
// and about.json sit at the repo root, so the embeds (and the test that guards
// them) physically cannot move. Every other Go file belongs under internal/,
// next to the package it serves. A new .go file dropped at the root fails here
// by name, before review has to catch it.
func TestRootPackageOnlyHoldsEntryAndEmbedGlue(t *testing.T) {
	root := findRepoRoot(t)
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatalf("read repo root: %v", err)
	}
	var got []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			got = append(got, e.Name())
		}
	}
	slices.Sort(got)
	want := []string{"i18n_embed.go", "i18n_embed_test.go", "main.go"}
	if !slices.Equal(got, want) {
		t.Errorf("root package .go files = %v, want exactly %v; new backend code belongs under internal/<pkg>, not the repo root (AGENTS.md: Root package layout)", got, want)
	}
}
