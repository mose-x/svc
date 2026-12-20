package pkgmgr

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"svc/internal/apperr"
	"svc/internal/config"
	"svc/internal/helpers"
	"svc/internal/logger"
	"svc/internal/sdk"
	"svc/internal/shimmanager"
)

// Service detects and manages SDK package managers (npm/yarn/pnpm,
// composer, pip): version detection, installation and updates, all run
// with the owning SDK's bin directories at the front of PATH and the
// machine's own PATH behind them, so the wrapper scripts those managers
// ship can still reach the system utilities they call.
type Service struct {
	cfg      *config.Config
	registry *sdk.Registry
	shimMgr  *shimmanager.Manager
	// newCommandContext overrides runScopedCommand's context factory in
	// tests (e.g. a 100ms bound); nil uses newScopedCommandContext (180s).
	newCommandContext func() (context.Context, context.CancelFunc)
}

// New wires a Service. registry may be nil in tests that only exercise the
// pure helpers (parsePipVersion, nodeSupportsCorepack, scoped contexts);
// shimMgr may be nil there too -- the post-mutation shim rescan is skipped.
func New(cfg *config.Config, registry *sdk.Registry, shimMgr *shimmanager.Manager) *Service {
	return &Service{cfg: cfg, registry: registry, shimMgr: shimMgr}
}

// managerParentSdk maps a package manager to the SDK whose bin directories
// its install writes into, for the post-mutation shim rescan.
func managerParentSdk(name string) string {
	switch name {
	case "npm", "yarn", "pnpm", "cnpm", "nrm", "corepack":
		return "nodejs"
	case "composer":
		return "php"
	case "pip":
		return "python"
	}
	return ""
}

// rescanShims reconciles the parent SDK's shims after a package-manager
// mutation: npm install -g / pip install land binaries in the version's bin
// dirs after the install-time shim snapshot, and without this they stay off
// PATH (shim gap report P1, node side).
func (s *Service) rescanShims(sdkType string) {
	if sdkType == "" || s.shimMgr == nil || s.registry == nil || s.cfg == nil {
		return
	}
	f := s.registry.Get(sdk.SdkType(sdkType))
	if f == nil {
		return
	}
	version := s.cfg.GetActiveVersion(sdkType)
	if version == "" {
		return
	}
	versionDir := s.cfg.SdkVersionDir(sdkType, version)
	if _, err := os.Stat(versionDir); err != nil {
		return
	}
	added, removed, err := s.shimMgr.RescanSdk(sdkType, versionDir, f.GetBinDirs())
	if err != nil {
		logger.Warn("Post-install shim rescan for %s failed: %v", sdkType, err)
		return
	}
	if len(added) > 0 || len(removed) > 0 {
		logger.Info("Post-install shim rescan for %s: +%d -%d", sdkType, len(added), len(removed))
	}
}

func (s *Service) GetPackageManagers(sdkType string) []sdk.PackageManagerInfo {
	if err := helpers.ValidatePathSegment(sdkType); err != nil {
		return nil
	}
	active := s.cfg.GetActiveVersion(sdkType)
	if active == "" {
		return nil
	}

	switch sdk.SdkType(sdkType) {
	case sdk.NodeJS:
		return s.probeAll(sdk.NodeJS, []pmCard{
			{name: "npm", cmd: "npm", args: []string{"--version"}},
			{name: "yarn", cmd: "yarn", args: []string{"--version"}},
			{name: "pnpm", cmd: "pnpm", args: []string{"--version"}},
			{name: "cnpm", cmd: "cnpm", args: []string{"--version"}},
			{name: "nrm", cmd: "nrm", args: []string{"--version"}},
			{name: "corepack", cmd: "corepack", args: []string{"--version"}},
		})
	case sdk.PHP:
		return s.probeAll(sdk.PHP, []pmCard{
			{name: "composer", cmd: "composer", args: []string{"--version"}},
		})
	case sdk.Python:
		cmd, args := pipProbe()
		return s.probeAll(sdk.Python, []pmCard{
			{name: "pip", cmd: cmd, args: args},
		})
	default:
		return nil
	}
}

// pmCard names one package-manager card: the label to show and the command
// whose version probe decides whether it is installed.
type pmCard struct {
	name string
	cmd  string
	args []string
}

// probeAll detects every card concurrently and returns the results in card
// order. Each probe is its own child process with its own 30s bound, so a
// sequential Node.js sweep costs the sum of six V8 startups -- seconds on a
// busy machine, during which a package manager installed moments ago still
// reads as missing. GetPackageManagers is already re-entered concurrently
// (every frontend call lands on its own goroutine), so overlapping probes are
// nothing new; this just stops one sweep from serializing its own.
func (s *Service) probeAll(parent sdk.SdkType, cards []pmCard) []sdk.PackageManagerInfo {
	results := make([]sdk.PackageManagerInfo, len(cards))
	var wg sync.WaitGroup
	for i, card := range cards {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = s.detectPM(card.name, card.cmd, card.args, parent)
		}()
	}
	wg.Wait()
	return results
}

// pipProbe returns the command and arguments that report the active Python's
// pip: through the interpreter on Windows, straight to the pip launcher
// everywhere else. Detection and installation share it, so "the card says pip
// is missing" and "install refuses because pip is already there" can never
// disagree about which probe they mean.
func pipProbe() (string, []string) {
	if runtime.GOOS == "windows" {
		return "python", []string{"-m", "pip", "--version"}
	}
	return "pip", []string{"--version"}
}

func (s *Service) detectPM(name, cmd string, args []string, parent sdk.SdkType) sdk.PackageManagerInfo {
	scopedPath := s.buildSdkPath(parent)
	fullPath := resolveInPath(cmd, scopedPath)
	if fullPath == cmd {
		return sdk.PackageManagerInfo{Name: name, Installed: false, ParentSdk: parent}
	}
	// H3: Bound version detection so a hung package manager doesn't block.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c := helpers.CreateCmdContext(ctx, fullPath, args...)
	// The scoped directories alone are not a usable PATH: pip is a /bin/sh
	// launcher that runs realpath and dirname to find its own interpreter, and
	// with no system directory to find them in it exits 126 -- which reads as
	// "pip is not installed" and puts an install button on a card that has pip.
	// Resolution above stays scoped to the SDK, so only the child's environment
	// widens.
	c.Env = helpers.ReplacePathEnv(os.Environ(), helpers.WithSystemPath(scopedPath))
	out, err := c.CombinedOutput()
	if err != nil {
		// The binary resolved but its version probe failed, so the card reads
		// "not installed" for a package manager that is on disk. Nothing else
		// records why -- the child's output dies with it -- so keep a bounded
		// tail that makes the gap diagnosable from a user log.
		logger.Warn("%s detection failed (%v): %s", name, err, truncatedTail(string(out), outputTailLen))
		return sdk.PackageManagerInfo{Name: name, Installed: false, ParentSdk: parent}
	}
	ver := strings.TrimSpace(string(out))
	if strings.Contains(ver, "Composer version") {
		parts := strings.Fields(ver)
		if len(parts) >= 3 {
			ver = parts[2]
		}
	}
	if name == "pip" {
		ver = parsePipVersion(string(out))
	}
	if name == "cnpm" {
		ver = parseCnpmVersion(string(out))
	}
	// Shims may print warnings before the version (e.g. Corepack's
	// packageManager notice on yarn); keep the first semver-looking line.
	if v := extractSemverLine(ver); v != "" {
		ver = v
	}
	return sdk.PackageManagerInfo{Name: name, Version: ver, Installed: true, ParentSdk: parent}
}

func parsePipVersion(raw string) string {
	ver := strings.TrimSpace(raw)
	if strings.HasPrefix(ver, "pip ") {
		parts := strings.Fields(ver)
		if len(parts) >= 2 {
			return parts[1]
		}
	}
	return ver
}

// parseCnpmVersion extracts the version from `cnpm --version`, which prints
// a multi-line report whose first line is "cnpm@X.Y.Z (path)" followed by
// npm/node/npminstall lines. Plain version outputs pass through.
func parseCnpmVersion(raw string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(raw), "\n", 2)[0])
	if strings.HasPrefix(line, "cnpm@") {
		token := strings.TrimPrefix(line, "cnpm@")
		if i := strings.IndexAny(token, " ("); i >= 0 {
			token = token[:i]
		}
		return token
	}
	return line
}

// semverLineRe matches a leading semantic version token on a line.
var semverLineRe = regexp.MustCompile(`^\d+\.\d+(\.\d+)?`)

// extractSemverLine returns the first line of raw that starts with a
// semantic version, or "" when no line qualifies (caller keeps its value).
func extractSemverLine(raw string) string {
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		line = strings.TrimSpace(line)
		if semverLineRe.MatchString(line) {
			return line
		}
	}
	return ""
}

// nodeSupportsCorepack returns true if the Node.js version is >= 16.9.0
// (corepack was introduced in Node.js 16.9.0). Falls back to false on parse error.
func nodeSupportsCorepack(version string) bool {
	version = strings.TrimPrefix(version, "v")
	parts := strings.Split(version, ".")
	major, _ := strconv.Atoi(parts[0])
	// M5: Any major > 16 supports corepack. Checked before the len(parts) < 2
	// guard so single-part versions like "18" (no minor) still return true
	// instead of falling through to false.
	if major > 16 {
		return true
	}
	if len(parts) < 2 {
		return false
	}
	minor, _ := strconv.Atoi(parts[1])
	if major == 16 && minor >= 9 {
		return true
	}
	return false
}

// pnpmSpecForNode returns the pnpm version spec compatible with the active
// Node version. pnpm majors adopt new Node APIs as hard requirements (pnpm 9
// needs Node >= 18.12; pnpm 10 needs node:sqlite, added in Node 23.4), so
// blindly installing pnpm@latest on older Node yields a binary that crashes
// at startup and a package-manager card that never shows a version.
func pnpmSpecForNode(nodeVersion string) string {
	nodeVersion = strings.TrimPrefix(nodeVersion, "v")
	parts := strings.Split(nodeVersion, ".")
	major, _ := strconv.Atoi(parts[0])
	minor := 0
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	switch {
	case major > 23 || (major == 23 && minor >= 4):
		return "latest" // pnpm 10+ (node:sqlite available)
	case major > 18 || (major == 18 && minor >= 12):
		return "9" // pnpm 9 requires Node >= 18.12
	case major > 16 || (major == 16 && minor >= 14):
		return "8" // pnpm 8 requires Node >= 16.14
	default:
		return "7" // last major supporting older Node lines
	}
}

func (s *Service) InstallPackageManager(name string) error {
	err := s.installPackageManager(name)
	if err == nil {
		s.rescanShims(managerParentSdk(name))
	}
	return err
}

func (s *Service) installPackageManager(name string) error {
	switch name {
	case "npm":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		// npm ships inside every Node.js, so there is nothing to fetch. The
		// refusal says that: answering with need-sdk here tells a user who has
		// Node.js installed to go and install Node.js.
		return apperr.New(apperr.PMBundled, map[string]string{"name": name, "sdk": "Node.js"})
	case "yarn":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		return s.installWithCorepackFallback("yarn", "latest", true)
	case "pnpm":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		return s.installWithCorepackFallback("pnpm", "latest", true)
	case "cnpm":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		// cnpm itself lives on the China mirror; the flag is a distinct argv
		// element so it never disturbs the user's configured registry.
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "cnpm", "--registry="+RegistryChina)
	case "nrm":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "nrm")
	case "corepack":
		if s.cfg.GetActiveVersion("nodejs") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Node.js"})
		}
		// Deliberately no `corepack enable` here: enable creates yarn/pnpm
		// shims and would silently change the other cards' state.
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "corepack")
	case "composer":
		if s.cfg.GetActiveVersion("php") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "PHP"})
		}
		return apperr.New(apperr.ComposerManual, map[string]string{"url": "https://getcomposer.org/download/"})
	case "pip":
		if s.cfg.GetActiveVersion("python") == "" {
			return apperr.New(apperr.NeedSdk, map[string]string{"name": name, "sdk": "Python"})
		}
		cmd, args := pipProbe()
		if s.detectPM("pip", cmd, args, sdk.Python).Installed {
			return apperr.New(apperr.PMBundled, map[string]string{"name": name, "sdk": "Python"})
		}
		// A Python that genuinely has no pip -- a build without its bundled
		// wheels, or one whose pip was deleted -- is bootstrapped from the
		// standard library, which needs no network. ensurepip is deliberately
		// not run when pip is already there: --upgrade would trade a pip the
		// user updated for the older one the interpreter bundles.
		return s.runScopedCommand("python", sdk.Python, "-m", "ensurepip", "--upgrade")
	default:
		return apperr.New(apperr.UnknownPackageManager, map[string]string{"name": name})
	}
}

func (s *Service) UpdatePackageManager(name string) error {
	err := s.updatePackageManager(name)
	if err == nil {
		s.rescanShims(managerParentSdk(name))
	}
	return err
}

func (s *Service) updatePackageManager(name string) error {
	switch name {
	case "npm":
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "npm@latest")
	case "yarn":
		return s.installWithCorepackFallback("yarn", "latest", false)
	case "pnpm":
		return s.installWithCorepackFallback("pnpm", "latest", false)
	case "cnpm":
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "cnpm@latest", "--registry="+RegistryChina)
	case "nrm":
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "nrm@latest")
	case "corepack":
		return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", "corepack@latest")
	case "composer":
		return s.runScopedCommand("composer", sdk.PHP, "self-update")
	case "pip":
		return s.runScopedCommand("python", sdk.Python, "-m", "pip", "install", "--upgrade", "pip")
	default:
		return apperr.New(apperr.UnknownPackageManager, map[string]string{"name": name})
	}
}

// buildSdkPath builds a PATH containing only the bin directories of the specified SDK's active version
func (s *Service) buildSdkPath(parent sdk.SdkType) string {
	active := s.cfg.GetActiveVersion(string(parent))
	if active == "" {
		return ""
	}
	f := s.registry.Get(parent)
	if f == nil {
		return ""
	}
	versionDir := s.cfg.SdkVersionDir(string(parent), active)
	var paths []string
	for _, binDir := range f.GetBinDirs() {
		if binDir == "" {
			paths = append(paths, versionDir)
		} else {
			paths = append(paths, filepath.Join(versionDir, binDir))
		}
	}
	sep := ":"
	if os.PathListSeparator == ';' {
		sep = ";"
	}
	return strings.Join(paths, sep)
}

// resolveInPath looks up a command in the specified PATH (bypasses system PATH)
func resolveInPath(cmd, searchPath string) string {
	if searchPath == "" {
		return cmd
	}
	sep := ";"
	exts := []string{""}
	if os.PathListSeparator == ':' {
		sep = ":"
	} else {
		// Probe real Windows launchers first: npm global installs also ship
		// extensionless POSIX sh wrappers (pnpm/yarn/...), which either fail
		// to execute or emit shim noise before the version.
		exts = []string{".cmd", ".exe", ".bat", ""}
	}
	for _, dir := range strings.Split(searchPath, sep) {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			p := filepath.Join(dir, cmd+ext)
			if info, err := os.Stat(p); err == nil && !info.IsDir() {
				return p
			}
		}
	}
	return cmd
}

// hasScopedCommand reports whether name resolves to a real file inside the
// scoped PATH of parent's active version. resolveInPath returns its input
// unchanged when nothing matches, which is also a valid (if unlikely) file
// name, so the comparison is the same one callers already use.
func (s *Service) hasScopedCommand(name string, parent sdk.SdkType) bool {
	return resolveInPath(name, s.buildSdkPath(parent)) != name
}

// installWithCorepackFallback installs/updates name (yarn|pnpm) at
// versionSpec via corepack when the active Node.js supports it, falling back
// to `npm install -g name@versionSpec` when corepack is missing or fails.
// Node >= 25 no longer ships corepack, and corepack prepare breaks when a
// package's npm registry signing key rotates (corepack 0.29.4 was the last
// release). A successful `corepack enable` leaves shims (pnpm/pnpm.cmd)
// behind even when prepare fails, and `npm install -g` refuses to overwrite
// them (EEXIST); a best-effort `corepack disable <name>` clears them before
// the fallback. The worst case is three bounded commands (corepack enable +
// prepare/disable + npm, each 180s). enableCorepack is true for fresh
// installs, false for updates.
//
// The corepack route also needs the binary to actually be there. The version
// gate cannot tell: Node >= 25 dropped corepack from the distribution, so on
// those versions the route is available only after `npm install -g corepack`.
// Probing up front keeps a missing corepack from costing two doomed execs and
// two WARN lines that read like a real failure.
func (s *Service) installWithCorepackFallback(name, versionSpec string, enableCorepack bool) error {
	if name == "pnpm" && versionSpec == "latest" {
		// pnpm@latest may require newer Node APIs than the active version
		// provides (e.g. node:sqlite on Node < 23.4); pin a compatible major.
		versionSpec = pnpmSpecForNode(s.cfg.GetActiveVersion("nodejs"))
	}
	if nodeSupportsCorepack(s.cfg.GetActiveVersion("nodejs")) && s.hasScopedCommand("corepack", sdk.NodeJS) {
		corepackOK := true
		if enableCorepack {
			if err := s.runScopedCommand("corepack", sdk.NodeJS, "enable"); err != nil {
				logger.Warn("corepack enable failed (%v); falling back to npm install -g %s@%s", err, name, versionSpec)
				corepackOK = false
			}
		}
		if corepackOK {
			if err := s.runScopedCommand("corepack", sdk.NodeJS, "prepare", name+"@"+versionSpec, "--activate"); err == nil {
				return nil
			} else {
				logger.Warn("corepack prepare %s@%s failed (%v); falling back to npm install -g", name, versionSpec, err)
			}
		}
		// Failed corepack may have left shims in the node dir (a successful
		// enable, or a previous install); remove them so npm doesn't EEXIST.
		// Best effort: a missing/broken corepack just falls through to npm.
		if err := s.runScopedCommand("corepack", sdk.NodeJS, "disable", name); err != nil {
			logger.Warn("corepack disable %s failed (%v); continuing with npm fallback", name, err)
		}
	}
	return s.runScopedCommand("npm", sdk.NodeJS, "install", "-g", name+"@"+versionSpec)
}

// scopedCommandTimeout bounds package-manager install/update commands so a
// hung process doesn't block forever. 180s (not 60s): corepack prepare and
// npm install -g routinely exceed a minute on slow networks or registries,
// and a mid-install timeout leaves the package manager in a half-done state.
const scopedCommandTimeout = 180 * time.Second

// newScopedCommandContext returns a context bounded by scopedCommandTimeout
// for runScopedCommand. Extracted so the bound is unit-testable.
func newScopedCommandContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), scopedCommandTimeout)
}

// outputTailLen bounds how much command output rides along in an exec-failed
// marker; long npm/corepack transcripts must not bloat the error JSON.
const outputTailLen = 500

// truncatedTail returns the last maxLen characters of s (whitespace-trimmed),
// prefixed with "..." when truncated. The cut snaps forward past UTF-8
// continuation bytes so the result never contains a split rune.
func truncatedTail(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxLen {
		return s
	}
	cut := len(s) - maxLen
	for cut < len(s) && s[cut]&0xC0 == 0x80 {
		cut++
	}
	return "..." + s[cut:]
}

// runScopedCommandCapture runs a command within the PATH scope of the
// specified SDK and returns its whitespace-trimmed combined output. Failures
// return the output alongside an apperr.ExecFailed marker carrying the
// command line and a bounded detail (timeout note, output tail, or the exec
// error such as "executable file not found") so the frontend can translate
// them instead of showing raw "exit status 1".
func (s *Service) runScopedCommandCapture(name string, parent sdk.SdkType, args ...string) (string, error) {
	scopedPath := s.buildSdkPath(parent)
	fullPath := resolveInPath(name, scopedPath)
	// H3: Bound install/update commands so a hung process doesn't block forever.
	newCtx := s.newCommandContext
	if newCtx == nil {
		newCtx = newScopedCommandContext
	}
	ctx, cancel := newCtx()
	defer cancel()
	cmd := helpers.CreateCmdContext(ctx, fullPath, args...)
	cmd.Env = helpers.ReplacePathEnv(os.Environ(), helpers.WithSystemPath(scopedPath))
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	cmdLine := strings.TrimSpace(name + " " + strings.Join(args, " "))
	if err == nil {
		if trimmed != "" {
			logger.Info("%s succeeded: %s", cmdLine, truncatedTail(trimmed, outputTailLen))
		}
		return trimmed, nil
	}
	var detail string
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		detail = fmt.Sprintf("timed out after %v", scopedCommandTimeout)
	case trimmed != "":
		detail = truncatedTail(trimmed, outputTailLen)
	default:
		detail = err.Error()
	}
	return trimmed, apperr.New(apperr.ExecFailed, map[string]string{"cmd": cmdLine, "detail": detail})
}

// runScopedCommand runs a command within the PATH scope of the specified SDK,
// discarding its output. See runScopedCommandCapture for error semantics.
func (s *Service) runScopedCommand(name string, parent sdk.SdkType, args ...string) error {
	_, err := s.runScopedCommandCapture(name, parent, args...)
	return err
}
