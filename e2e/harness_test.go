//go:build e2e

// Package e2e drives the compiled svc binary as a child process against a
// throwaway HOME. It exists because the unit suite, by design, injects every
// seam: it never writes a real shim, never edits a real shell rc, never lets
// the kernel resolve argv[0], and never crosses a process boundary. Every bug
// this project has shipped past its unit tests lived in exactly those places --
// a shim that routed to the wrong version, a PATH entry the uninstaller left
// behind, a window that opened where help was promised.
//
// The suite is behind the `e2e` build tag so `go test ./...` stays fast and
// dependency-free; CI runs it as its own job on all three operating systems:
//
//	go test -tags e2e ./e2e/...
//
// Nothing here touches the network or the developer's real ~/.svc: SDKs are
// stand-in binaries compiled from a five-line program, and HOME (USERPROFILE on
// Windows) points at t.TempDir() for every test.
package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	// svcBin is the binary under test, built once for the whole run.
	svcBin string
	// fakeDir holds the stand-in SDK module and the binaries built from it.
	fakeDir string
	// fakeCache memoizes one stand-in binary per version string.
	fakeCache sync.Map
)

// fakeSource is a complete SDK as far as svc can tell: an executable that
// answers --version (and every other argument) with its version line. Building
// it with the Go toolchain rather than shipping a shell script is what makes the
// same fixture work on Windows, where a .sh file is not executable at all.
const fakeSource = `package main

import "fmt"

var version = "v0.0.0"

func main() { fmt.Println(version) }
`

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "svc-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: temp dir:", err)
		os.Exit(1)
	}
	root, err := filepath.Abs("..")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: repo root:", err)
		os.Exit(1)
	}

	// On Windows the app //go:embeds a console-subsystem shim binary
	// (internal/shimmanager/svc-shim.windows.exe) that git carries as an empty
	// placeholder: the release pipeline overwrites it with the real thing
	// before `wails build`, and committing the built exe would churn a binary
	// on every change. A plain `go build` here would embed the empty file, every
	// shim would be a zero-byte exe, and the suite would fail for a reason that
	// has nothing to do with the code under test -- which is exactly what
	// happened on the first CI run of this job. Build the shim first and put the
	// placeholder back afterwards, so the suite never leaves a tracked file
	// modified.
	restore := func() {}
	if runtime.GOOS == "windows" {
		placeholder := filepath.Join(root, "internal", "shimmanager", "svc-shim.windows.exe")
		original, err := os.ReadFile(placeholder)
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e: reading the shim placeholder:", err)
			os.Exit(1)
		}
		if out, err := goBuildPkg(root, "./cmd/svc-shim", placeholder, "CGO_ENABLED=0"); err != nil {
			fmt.Fprintf(os.Stderr, "e2e: building svc-shim: %v\n%s", err, out)
			os.Exit(1)
		}
		restore = func() {
			if err := os.WriteFile(placeholder, original, 0o644); err != nil {
				fmt.Fprintln(os.Stderr, "e2e: restoring the shim placeholder:", err)
			}
		}
	}

	// CGO_ENABLED=0 matches CI: the shim and CLI paths are pure Go, so the
	// suite needs no webkit/GTK toolchain and runs on every runner.
	svcBin = filepath.Join(dir, exeName("svc"))
	if out, err := goBuild(root, svcBin, nil, "CGO_ENABLED=0"); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: building svc: %v\n%s", err, out)
		os.Exit(1)
	}

	fakeDir = filepath.Join(dir, "fake")
	if err := os.MkdirAll(fakeDir, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: fake dir:", err)
		os.Exit(1)
	}
	for name, body := range map[string]string{
		"go.mod":  "module fakebin\n\ngo 1.25\n",
		"main.go": fakeSource,
	} {
		if err := os.WriteFile(filepath.Join(fakeDir, name), []byte(body), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "e2e: fake source:", err)
			os.Exit(1)
		}
	}

	// os.Exit skips deferred calls, so the cleanup runs explicitly: a leftover
	// temp dir would not matter on a CI runner, but a modified tracked file
	// would show up as a dirty tree for whoever runs the suite locally.
	code := m.Run()
	restore()
	os.RemoveAll(dir)
	os.Exit(code)
}

// goBuild compiles the package in dir. ldflags and extra env are appended to
// the inherited environment so the Go toolchain still finds its cache and proxy.
func goBuild(dir, out string, ldflags []string, extraEnv ...string) ([]byte, error) {
	return goBuildArgs(dir, out, ldflags, extraEnv...)
}

// goBuildPkg compiles one package path, for the cases that are not the module
// root (the Windows console shim lives in ./cmd/svc-shim).
func goBuildPkg(dir, pkg, out string, extraEnv ...string) ([]byte, error) {
	return goBuildArgs(dir, out, nil, append([]string{pkg}, extraEnv...)...)
}

func goBuildArgs(dir, out string, ldflags []string, rest ...string) ([]byte, error) {
	args := []string{"build", "-o", out}
	if len(ldflags) > 0 {
		args = append(args, "-ldflags", strings.Join(ldflags, " "))
	}
	// The package path comes first, then any extra environment assignments.
	var pkg string
	var extraEnv []string
	for _, r := range rest {
		if strings.HasPrefix(r, "./") {
			pkg = r
			continue
		}
		extraEnv = append(extraEnv, r)
	}
	if pkg == "" {
		pkg = "."
	}
	args = append(args, pkg)
	cmd := exec.Command("go", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), extraEnv...)
	return cmd.CombinedOutput()
}

func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// fakeBinary returns a stand-in SDK executable that prints version.
func fakeBinary(t *testing.T, version string) string {
	t.Helper()
	if path, ok := fakeCache.Load(version); ok {
		return path.(string)
	}
	out := filepath.Join(fakeDir, exeName("fake-"+strings.NewReplacer(".", "-", "v", "").Replace(version)))
	if body, err := goBuild(fakeDir, out, []string{"-X", "main.version=" + version}); err != nil {
		t.Fatalf("building the %s stand-in: %v\n%s", version, err, body)
	}
	fakeCache.Store(version, out)
	return out
}

// home is one throwaway machine: a HOME directory, the SVC store inside it, and
// the environment every child process runs with.
type home struct {
	root  string
	svc   string
	shims string
	env   []string
}

func newHome(t *testing.T) *home {
	t.Helper()
	root := t.TempDir()
	h := &home{
		root:  root,
		svc:   filepath.Join(root, ".svc"),
		shims: filepath.Join(root, ".svc", "shims"),
	}

	// Inherit the machine's environment (Windows needs SystemRoot and friends
	// to start a process at all) but strip every variable that could point a
	// child back at the developer's real home or store.
	var env []string
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(key) {
		case "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "PATH":
			continue
		}
		if strings.HasPrefix(strings.ToUpper(key), "SVC_") {
			continue
		}
		env = append(env, kv)
	}
	// A terminal that has already sourced ~/.svc.rc has the shims dir first on
	// PATH. Modelling that from the start is what makes `svc doctor`'s "Shims
	// dir on PATH" check meaningful here instead of always Broken.
	sep := string(os.PathListSeparator)
	pathKey, pathVal := "PATH", ""
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "PATH") {
			pathKey, pathVal = k, v
			break
		}
	}
	if pathVal != "" {
		env = append(env, pathKey+"="+h.shims+sep+pathVal)
	} else {
		env = append(env, pathKey+"="+h.shims)
	}

	env = append(env, "HOME="+root, "USERPROFILE="+root, "SVC_LANG=en")
	if runtime.GOOS == "windows" {
		drive := filepath.VolumeName(root)
		env = append(env, "HOMEDRIVE="+drive, "HOMEPATH="+strings.TrimPrefix(root, drive))
	} else {
		// Pin the shell so the rc-file assertions know which file to read.
		env = append(env, "SHELL=/bin/bash")
	}
	h.env = env
	return h
}

type result struct {
	code   int
	stdout string
	stderr string
}

// run executes the binary under test with no tty on any stream, which is the
// condition the CLI contract is written for.
func (h *home) run(t *testing.T, args ...string) result {
	t.Helper()
	return runWith(t, h, svcBin, args...)
}

func runWith(t *testing.T, h *home, bin string, args ...string) result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = h.root
	cmd.Env = h.env
	cmd.Stdin = strings.NewReader("")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	res := result{stdout: stdout.String(), stderr: stderr.String()}
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("running %s %v: %v\nstderr:\n%s", filepath.Base(bin), args, err, res.stderr)
		}
		res.code = exit.ExitCode()
	}
	return res
}

// mustRun fails the test unless the command succeeded, and returns its result.
func (h *home) mustRun(t *testing.T, args ...string) result {
	t.Helper()
	res := h.run(t, args...)
	if res.code != 0 {
		t.Fatalf("svc %v exited %d, want 0\nstdout:\n%s\nstderr:\n%s", args, res.code, res.stdout, res.stderr)
	}
	return res
}

// runShim executes a shim by its own name, which is the whole point of the
// argv[0] dispatch: the file is the svc binary, and the name selects the SDK.
func (h *home) runShim(t *testing.T, name string, args ...string) result {
	t.Helper()
	path := filepath.Join(h.shims, exeName(name))
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("shim %s is missing: %v", path, err)
	}
	return runWith(t, h, path, args...)
}

// fakeNodeSDK writes a directory that passes the importer's critical-file check
// for Node.js on the running platform: bin/node + bin/npm on Unix, node.exe +
// npm.cmd on Windows.
func fakeNodeSDK(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	node := fakeBinary(t, "v"+version)
	if runtime.GOOS == "windows" {
		copyExecutable(t, node, filepath.Join(dir, "node.exe"))
		writeFile(t, filepath.Join(dir, "npm.cmd"), "@echo off\r\necho 10.2.4\r\n")
		return dir
	}
	bin := filepath.Join(dir, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	copyExecutable(t, node, filepath.Join(bin, "node"))
	copyExecutable(t, fakeBinary(t, "10.2.4"), filepath.Join(bin, "npm"))
	return dir
}

func copyExecutable(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(raw)
}

func trimmed(s string) string { return strings.TrimSpace(s) }
