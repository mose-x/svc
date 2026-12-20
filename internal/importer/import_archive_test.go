//go:build !windows

package importer

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"svc/internal/config"
	"svc/internal/pathmgr"
	"svc/internal/sdk"
	"svc/internal/shimmanager"
)

// writeGoTarball builds a stand-in for a vendor Go tarball: one top-level
// go/ directory wrapping bin/go and bin/gofmt, where the "binaries" are shell
// scripts answering the verify command. The real tarball cannot be fetched
// in a unit test, and a linux-arm64 binary cannot exec on every CI host.
func writeGoTarball(t *testing.T, version string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "go.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	dirs := []string{"go", "go/bin"}
	for _, d := range dirs {
		if err := tw.WriteHeader(&tar.Header{Name: d + "/", Mode: 0755, Typeflag: tar.TypeDir}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"go", "gofmt"} {
		body := "#!/bin/sh\necho \"" + name + " version " + version + " linux/amd64\"\n"
		if err := tw.WriteHeader(&tar.Header{Name: "go/bin/" + name, Mode: 0755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return archive
}

// TestImportLocalSdkAcceptsAWrappedVendorTarball is the end-to-end half of the
// DetectSdkRoot fix: go1.x.tar.gz extracts to a single go/ wrapper directory,
// which the old root detection rejected with "executable not found", so no
// vendor Go archive could be imported at all.
func TestImportLocalSdkAcceptsAWrappedVendorTarball(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	cfg, err := config.NewConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.SetHomeDir(home)
	cfg.SetSvcDir(filepath.Join(home, ".svc"))
	registry := sdk.NewRegistry(cfg, nil)
	shimMgr := shimmanager.New(cfg)
	pathMgr := pathmgr.NewPathManager(cfg)
	pathMgr.SetShimManager(shimMgr)
	s := New(cfg, registry, pathMgr, shimMgr, nil)

	archive := writeGoTarball(t, "go1.22.0")
	if err := s.ImportLocalSdk("go", archive); err != nil {
		t.Fatalf("ImportLocalSdk on a wrapped vendor tarball: %v", err)
	}
	if got := cfg.GetActiveVersion("go"); got != "1.22.0" {
		t.Errorf("active go = %q, want 1.22.0", got)
	}
	for _, rel := range []string{filepath.Join("go", "bin", "go"), filepath.Join("go", "bin", "gofmt")} {
		if _, err := os.Stat(filepath.Join(cfg.SdkVersionDir("go", "1.22.0"), rel)); err != nil {
			t.Errorf("imported tree missing %s: %v", rel, err)
		}
	}
}
