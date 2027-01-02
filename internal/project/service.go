package project

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"svc/internal/apperr"
	"svc/internal/config"
	"svc/internal/sdk"
)

// Resolution is one SDK's answer inside a project: what the project pins, what
// the global configuration says, which of the two wins, and whether the winner
// is on disk. It is the same value the GUI binds and the CLI prints, so the two
// shells cannot describe the same directory two different ways.
type Resolution struct {
	// SDK is the registry identifier, e.g. "nodejs".
	SDK string `json:"sdk"`
	// DisplayName is the human name, e.g. "Node.js".
	DisplayName string `json:"displayName"`
	// ProjectVersion is what the project's .svc.toml pins; empty when it pins
	// nothing for this SDK.
	ProjectVersion string `json:"projectVersion"`
	// GlobalVersion is the globally active version; empty when none is set.
	GlobalVersion string `json:"globalVersion"`
	// EffectiveVersion is what a command run in this project executes: the
	// pin when there is one, otherwise the global version.
	EffectiveVersion string `json:"effectiveVersion"`
	// Source is SourceProject, SourceGlobal or SourceNone.
	Source string `json:"source"`
	// Installed reports whether EffectiveVersion is installed.
	Installed bool `json:"installed"`
	// Missing reports a project pin whose version is not installed. The shim
	// refuses to run that SDK in this directory rather than fall back to the
	// global version: a project that asked for 20.x must not silently get 22.x.
	Missing bool `json:"missing"`
}

// View is one project as both shells present it: the registered path, the pins
// its .svc.toml holds right now, and the resolution of every SDK.
type View struct {
	// Path is the project directory, absolute and cleaned.
	Path string `json:"path"`
	// Name is the directory's base name, for lists that need one word.
	Name string `json:"name"`
	// File is the .svc.toml path when the project has one, empty otherwise.
	File string `json:"file"`
	// HasFile reports whether a .svc.toml exists in the project directory.
	HasFile bool `json:"hasFile"`
	// Pins is the parsed content of .svc.toml; empty when absent or invalid.
	Pins map[string]string `json:"pins"`
	// SDKs is every registry SDK in display order, resolved against the pins.
	SDKs []Resolution `json:"sdks"`
	// Error describes why the project cannot be read -- a malformed .svc.toml
	// or a directory that no longer exists. Empty when the project is healthy.
	// A broken file is reported on the view instead of failing the whole list,
	// so one bad repository does not hide the others.
	Error string `json:"error,omitempty"`
	// Missing reports that the registered directory itself is gone, as opposed
	// to Error describing a .svc.toml that is malformed while the directory is
	// still there. Only a missing directory is what PruneMissing unregisters;
	// a broken file is a project worth keeping so it can be repaired.
	Missing bool `json:"missing,omitempty"`
}

// Service is the project-scoped layer both shells share: it resolves pins
// against the global configuration and owns every write to a .svc.toml and to
// the project registry.
type Service struct {
	cfg *config.Config
}

// NewService builds the service over an already-resolved Config, the same way
// every other service takes its dependencies from appcore.
func NewService(cfg *config.Config) *Service { return &Service{cfg: cfg} }

// Resolve combines one SDK's global state with the project's pins.
func (s *Service) Resolve(sdkID string, pins map[string]string) Resolution {
	global := s.cfg.GetActiveVersion(sdkID)
	installed, _ := s.cfg.GetInstalledVersions(sdkID)
	pin := pins[sdkID]

	res := Resolution{
		SDK:            sdkID,
		DisplayName:    sdk.SdkDisplayName(sdk.SdkType(sdkID)),
		ProjectVersion: pin,
		GlobalVersion:  global,
	}
	switch {
	case pin != "":
		res.EffectiveVersion = pin
		res.Source = SourceProject
	case global != "":
		res.EffectiveVersion = global
		res.Source = SourceGlobal
	default:
		res.Source = SourceNone
	}
	if res.EffectiveVersion != "" {
		res.Installed = slices.Contains(installed, res.EffectiveVersion)
	}
	res.Missing = pin != "" && !slices.Contains(installed, pin)
	return res
}

// ResolveAll resolves every SDK the registry knows, in display order.
func (s *Service) ResolveAll(pins map[string]string) []Resolution {
	order := sdk.DefaultCatalog().Order()
	out := make([]Resolution, 0, len(order))
	for _, kind := range order {
		out = append(out, s.Resolve(string(kind), pins))
	}
	return out
}

// View reads the project rooted at dir. It never fails: a missing directory or
// a malformed .svc.toml is described in View.Error, and the SDKs still resolve
// against the global configuration so the caller can render something useful.
func (s *Service) View(dir string) View {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	abs = canonicalDir(filepath.Clean(abs))
	view := View{
		Path: abs,
		Name: filepath.Base(abs),
		Pins: map[string]string{},
	}
	info, statErr := os.Stat(abs)
	if statErr != nil || !info.IsDir() {
		view.Error = "the directory does not exist: " + abs
		view.Missing = true
		view.SDKs = s.ResolveAll(nil)
		return view
	}
	file := filepath.Join(abs, FileName)
	if fi, err := os.Stat(file); err == nil && fi.Mode().IsRegular() {
		view.HasFile = true
		view.File = file
		pins, err := Read(file)
		if err != nil {
			view.Error = err.Error()
			view.SDKs = s.ResolveAll(nil)
			return view
		}
		view.Pins = pins
	}
	view.SDKs = s.ResolveAll(view.Pins)
	return view
}

// ViewForCWD is the view a read command shows under --project: the project
// governing the working directory (the nearest .svc.toml), or the working
// directory itself when none governs it -- in which case every SDK resolves
// from the global configuration and HasFile is false.
func (s *Service) ViewForCWD(cwd string) View {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return s.View(cwd)
	}
	abs = filepath.Clean(abs)
	if file := Discover(abs, s.cfg.HomeDir()); file != "" {
		return s.View(filepath.Dir(file))
	}
	return s.View(abs)
}

// Projects returns the view of every registered project, in registration
// order. A registry file that cannot be read is the only error: a broken
// project is reported on its own View.
func (s *Service) Projects() ([]View, error) {
	dirs, err := NewRegistry(s.cfg.SvcDir()).List()
	if err != nil {
		return nil, err
	}
	views := make([]View, 0, len(dirs))
	for _, dir := range dirs {
		views = append(views, s.View(dir))
	}
	return views, nil
}

// Register adds dir to the project registry. It only registers: nothing is
// created inside the directory, and a project without a .svc.toml is a
// legitimate entry whose file appears the first time a pin is written.
func (s *Service) Register(dir string) error {
	abs, err := s.existingDir(dir)
	if err != nil {
		return err
	}
	return NewRegistry(s.cfg.SvcDir()).Add(abs)
}

// Unregister removes dir from the project registry. It never touches the
// directory itself; the .svc.toml in the repository stays where it is.
func (s *Service) Unregister(dir string) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	return NewRegistry(s.cfg.SvcDir()).Remove(canonicalDir(filepath.Clean(abs)))
}

// PruneMissing unregisters every project whose directory no longer exists and
// returns the paths it removed, in registration order. A project whose
// directory is still there but whose .svc.toml is malformed is kept: the file
// can be repaired, and forgetting the project would hide the problem.
//
// The registry is written at most once: when nothing is missing it is not
// touched at all, so a read-only registry stays readable.
func (s *Service) PruneMissing() ([]string, error) {
	reg := NewRegistry(s.cfg.SvcDir())
	dirs, err := reg.List()
	if err != nil {
		return nil, err
	}
	removed := make([]string, 0)
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			removed = append(removed, dir)
		}
	}
	for _, dir := range removed {
		if err := reg.Remove(dir); err != nil {
			return removed, err
		}
	}
	return removed, nil
}

// Canonical returns dir with symlinks resolved where the filesystem allows,
// so a caller reporting a project path reports the one the registry stores.
// A path that does not exist comes back unchanged.
func Canonical(dir string) string { return canonicalDir(dir) }

// canonicalDir resolves symlinks when it can. A project's identity is the
// directory it really is: on macOS /tmp is a link to /private/tmp, so a
// directory registered through one spelling and removed through the other
// would otherwise look like two different projects (or none at all). A path
// that cannot be resolved -- a directory that has already been deleted -- is
// returned unchanged, so unregistering a vanished project still works.
func canonicalDir(dir string) string {
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		return resolved
	}
	return dir
}

// ProjectDirFor decides which directory a pin write targets when the user gave
// no explicit one: the directory of the nearest .svc.toml governing cwd, or
// cwd itself when none exists yet (so the file is created where the user is
// standing). cwd == home is refused -- $HOME is never a project.
func (s *Service) ProjectDirFor(cwd string) (string, error) {
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if s.isHome(abs) {
		return "", apperr.New(apperr.ProjectHomeRefused, nil)
	}
	if file := Discover(abs, s.cfg.HomeDir()); file != "" {
		return filepath.Dir(file), nil
	}
	return abs, nil
}

// SetPin writes one pin into the project's .svc.toml, creating the file when
// the project has none, and registers the project so the window shows it. It
// returns the file that was written.
func (s *Service) SetPin(projectDir, sdkID, version string) (string, error) {
	abs, err := s.existingDir(projectDir)
	if err != nil {
		return "", err
	}
	file := filepath.Join(abs, FileName)
	if err := SetPin(file, sdkID, version); err != nil {
		return file, err
	}
	if err := NewRegistry(s.cfg.SvcDir()).Add(abs); err != nil {
		return file, err
	}
	return file, nil
}

// UnsetPin removes one pin from the project's .svc.toml. changed is false when
// the SDK was not pinned there, which is a success: the state the caller asked
// for already holds. The project stays registered either way.
func (s *Service) UnsetPin(projectDir, sdkID string) (file string, changed bool, err error) {
	abs, err := s.existingDir(projectDir)
	if err != nil {
		return "", false, err
	}
	file = filepath.Join(abs, FileName)
	changed, err = UnsetPin(file, sdkID)
	return file, changed, err
}

// existingDir resolves dir to an absolute, existing directory that is not the
// user's home directory.
func (s *Service) existingDir(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if s.isHome(abs) {
		return "", apperr.New(apperr.ProjectHomeRefused, nil)
	}
	info, err := os.Stat(abs)
	if err != nil || !info.IsDir() {
		return "", apperr.New(apperr.PathNotExist, map[string]string{"path": dir})
	}
	abs = canonicalDir(abs)
	if s.isHome(abs) {
		return "", apperr.New(apperr.ProjectHomeRefused, nil)
	}
	return abs, nil
}

// isHome reports whether dir names the user's home directory. Windows paths
// compare case-insensitively, like the filesystem they name.
func (s *Service) isHome(dir string) bool {
	home := s.cfg.HomeDir()
	if home == "" {
		return false
	}
	if abs, err := filepath.Abs(home); err == nil {
		home = abs
	}
	home = filepath.Clean(home)
	if home == dir {
		return true
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(home, dir)
	}
	return false
}
