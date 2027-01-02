// Package gui is the Wails binding facade. It holds no business logic: every
// method delegates to an internal service assembled by internal/appcore, the
// same assembly point the CLI uses. Only the entry wiring (main.go) and the
// go:embed glue (i18n_embed.go) live in the root package; everything else
// belongs under internal/ (guarded by internal/packaging/repo_layout_test.go).
package gui

import (
	"context"
	"fmt"
	"os"
	"slices"

	"svc/internal/appcore"
	"svc/internal/apperr"
	"svc/internal/config"
	"svc/internal/importer"
	"svc/internal/installer"
	"svc/internal/logger"
	"svc/internal/logmgr"
	"svc/internal/migrate"
	"svc/internal/pathmgr"
	"svc/internal/pkgmgr"
	"svc/internal/project"
	"svc/internal/proxy"
	"svc/internal/sdk"
	"svc/internal/settings"
	"svc/internal/shimmanager"
	"svc/internal/storage"
	"svc/internal/svclock"
	"svc/internal/update"
	"svc/internal/wailsrt"

	"github.com/wailsapp/wails/v2/pkg/options"
	wailsRuntime "github.com/wailsapp/wails/v2/pkg/runtime"
)

// errUninitialized is returned by bindings whose backing service is only
// created in startup (registry-dependent). The message matches the original
// inline error text.
var errUninitialized = fmt.Errorf("application not fully initialized")

// logOp records the outcome of a frontend-facing operation. Every Wails
// binding funnels through here so all user operations (success AND failure)
// land in the log file, on every platform. Sensitive arguments (tokens)
// must never be interpolated — callers pass only the operation name.
func logOp(op string, err error) {
	if err != nil {
		logger.Error("%s failed: %v", op, err)
		return
	}
	logger.Info("%s: ok", op)
}

// logCall records an argument-less query-type operation (it never fails).
func logCall(op string) { logger.Info("%s", op) }

// App struct - Wails bound core structure. It is a thin facade: all business
// logic lives in internal service packages, assembled by internal/appcore --
// the same assembly point the CLI uses -- and exposed here to the Wails
// frontend.
type App struct {
	ctx          context.Context
	home         *appcore.Home
	cfg          *config.Config
	registry     *sdk.Registry
	pathMgr      pathmgr.PathManager
	shimMgr      *shimmanager.Manager
	settings     *config.SettingsManager
	proxySvc     *proxy.Service
	settingsSvc  *settings.Service
	storageMgr   *storage.Manager
	updater      *update.Updater
	pkgmgrSvc    *pkgmgr.Service
	installerSvc *installer.Service
	importerSvc  *importer.Service
	projects     *project.Service
	appInfo      update.AppInfo
	watchCancel  context.CancelFunc
	screenCancel context.CancelFunc
}

// withOpLock serializes every mutating binding on the same SVC-dir operation
// lock the CLI's runner.withOpLock uses, closing the terminal-vs-GUI half of
// the concurrency contract (design doc section 6.1/7.5 deferred item): an
// install running in the window and one running in a terminal now queue
// instead of racing on config.json, shims.json and the version tree. The lock
// is not re-entrant, so only these outermost binding wrappers take it -- no
// service calls another locked binding, and CancelInstall deliberately stays
// outside (it must reach an install that HOLDS the lock).
func (a *App) withOpLock(fn func() error) error {
	return svclock.With(a.cfg.SvcDir(), nil, fn)
}

// runtimeAdapter implements wailsrt.Runtime on top of the Wails runtime so
// the internal service packages stay free of any Wails dependency.
type runtimeAdapter struct{ ctx context.Context }

func (r *runtimeAdapter) Context() context.Context { return r.ctx }

func (r *runtimeAdapter) EventsEmit(eventName string, data ...any) {
	wailsRuntime.EventsEmit(r.ctx, eventName, data...)
}

func (r *runtimeAdapter) OpenFileDialog(title string, filters []wailsrt.FileFilter) (string, error) {
	fs := make([]wailsRuntime.FileFilter, len(filters))
	for i, f := range filters {
		fs[i] = wailsRuntime.FileFilter{DisplayName: f.DisplayName, Pattern: f.Pattern}
	}
	return wailsRuntime.OpenFileDialog(r.ctx, wailsRuntime.OpenDialogOptions{Title: title, Filters: fs})
}

func (r *runtimeAdapter) OpenDirectoryDialog(title string) (string, error) {
	return wailsRuntime.OpenDirectoryDialog(r.ctx, wailsRuntime.OpenDialogOptions{Title: title})
}

func (r *runtimeAdapter) Quit() { wailsRuntime.Quit(r.ctx) }

// BackgroundColour returns the native window background matching the saved
// theme, so the frame shown before the WebView's first paint is theme-coloured
// rather than a blank flash. "system" follows the OS appearance (a light
// system used to get a dark flash). It is a package function, not a method,
// so it stays out of the Wails binding surface.
func BackgroundColour(a *App) *options.RGBA {
	theme := "system"
	if a.settings != nil {
		theme = a.settings.Get().Theme
	}
	if !backgroundIsDark(theme, systemIsDark()) {
		return &options.RGBA{R: 0xf5, G: 0xf5, B: 0xf5, A: 0xff}
	}
	return &options.RGBA{R: 0x14, G: 0x14, B: 0x14, A: 0xff}
}

// NewApp creates an App instance. aboutJSON is the embedded about.json passed
// in from the root package: go:embed can only reach files inside its own
// directory tree, so the embed itself must stay at the repo root.
func NewApp(aboutJSON []byte) *App {
	home, err := appcore.OpenHome(aboutJSON)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to %v\n", err)
		os.Exit(1)
	}
	return &App{
		home:        home,
		cfg:         home.Cfg,
		settings:    home.Settings,
		shimMgr:     home.ShimMgr,
		pathMgr:     home.PathMgr,
		proxySvc:    home.Proxy,
		settingsSvc: home.SettingsSvc,
		appInfo:     home.AppInfo,
	}
}

// Startup is called on application launch (wails OnStartup).
func (a *App) Startup(ctx context.Context) {
	a.ctx = ctx
	rt := &runtimeAdapter{ctx: ctx}

	// The service graph, the install-path override and the self-heal steps all
	// come from appcore, so the CLI ends up with exactly the same services --
	// and produces exactly the same on-disk state -- as the GUI does here.
	core, err := a.home.Bootstrap(ctx, rt, appcore.LevelWrite)
	if err != nil {
		logger.Error("Service bootstrap failed: %v", err)
		return
	}
	a.registry = core.Registry
	a.storageMgr = core.Storage
	a.updater = core.Updater
	a.pkgmgrSvc = core.PkgMgr
	a.installerSvc = core.Installer
	a.importerSvc = core.Importer
	a.projects = core.Projects

	// GUI-only: re-point any svc/legacy shortcut whose icon/target still
	// references the old renamed folder (Windows only; no-op elsewhere).
	migrate.RepairShortcutIcons()

	// GUI-only: one-time rename migration for pre-rename self-updated installs.
	// No-op off Windows and for installs that already run under the svc name.
	// Needs a dialog, so it never moves into appcore.
	migrate.MaybeShowLegacyMigrationPrompt(ctx, rt)

	// Fit the window to the real screen now that it is queryable, and keep it
	// inside a shrinking desktop (windowsize.go).
	ApplyScreenFit(ctx)
	a.screenCancel = startScreenWatcher(ctx)

	// Cross-process invalidation: refetch the open views when a CLI command
	// changes the shared on-disk state (see watch.go).
	a.watchCancel = startStateWatcher(context.Background(), rt, a.home.Cfg.HomeDir(), a.home.Cfg.SvcDir(), func() {
		_ = a.home.Cfg.Reload()
		a.home.Settings.Reload()
	})
}

// Shutdown is called on application exit (wails OnShutdown).
func (a *App) Shutdown(ctx context.Context) {
	logger.Info("Application shutting down...")
	if a.watchCancel != nil {
		a.watchCancel()
	}
	if a.screenCancel != nil {
		a.screenCancel()
	}
	if a.installerSvc != nil {
		a.installerSvc.CancelAll()
	}
	logger.Info("Application shutdown complete")
}

// GetPathEntries retrieves all PATH entries
func (a *App) GetPathEntries() ([]pathmgr.PathEntry, error) {
	entries, err := a.pathMgr.GetAllPathEntries()
	logOp("GetPathEntries", err)
	return entries, err
}

// CheckProxy verifies that the configured proxy can reach the given URL.
func (a *App) CheckProxy(targetURL string) error {
	err := a.proxySvc.CheckProxy(targetURL)
	logOp(fmt.Sprintf("CheckProxy(%s)", targetURL), err)
	return err
}

// GetSettings returns the settings with the GitHub token masked.
func (a *App) GetSettings() config.AppSettings {
	logCall("GetSettings")
	return a.settingsSvc.Get()
}

// SaveSettings persists a settings snapshot (owned fields are preserved).
func (a *App) SaveSettings(s config.AppSettings) error {
	err := a.withOpLock(func() error { return a.settingsSvc.Save(s) })
	logOp("SaveSettings", err)
	return err
}

// SaveGithubToken stores (or clears, when empty) the GitHub PAT.
func (a *App) SaveGithubToken(token string) error {
	// The token value itself must never reach the log.
	op := "SaveGithubToken"
	if token == "" {
		op = "ClearGithubToken"
	}
	err := a.withOpLock(func() error { return a.settingsSvc.SaveGithubToken(token) })
	logOp(op, err)
	return err
}

// GetDefaultEndpoints lists the built-in endpoint presets.
func (a *App) GetDefaultEndpoints() []sdk.EndpointInfo {
	logCall("GetDefaultEndpoints")
	return a.settingsSvc.GetDefaultEndpoints()
}

// GetEndpoints returns the custom endpoint overrides.
func (a *App) GetEndpoints() map[string]string {
	logCall("GetEndpoints")
	return a.settingsSvc.GetEndpoints()
}

// SaveEndpoints replaces the custom endpoint overrides.
func (a *App) SaveEndpoints(endpoints map[string]string) error {
	err := a.withOpLock(func() error { return a.settingsSvc.SaveEndpoints(endpoints) })
	logOp(fmt.Sprintf("SaveEndpoints(%d)", len(endpoints)), err)
	return err
}

// GetLogFiles lists the application log files.
func (a *App) GetLogFiles() ([]logger.LogFileInfo, error) {
	files, err := logmgr.GetLogFiles()
	logOp("GetLogFiles", err)
	return files, err
}

// GetLogContent returns the content of one log file.
func (a *App) GetLogContent(filename string) (string, error) {
	content, err := logmgr.GetLogContent(filename)
	logOp(fmt.Sprintf("GetLogContent(%s)", filename), err)
	return content, err
}

// CleanLogs removes all log files.
func (a *App) CleanLogs() error {
	err := logmgr.CleanLogs()
	logOp("CleanLogs", err)
	return err
}

// DeleteLogFile removes a single log file.
func (a *App) DeleteLogFile(filename string) error {
	err := logmgr.DeleteLogFile(filename)
	logOp(fmt.Sprintf("DeleteLogFile(%s)", filename), err)
	return err
}

// GetLogDir returns the active log directory.
func (a *App) GetLogDir() string {
	logCall("GetLogDir")
	return logmgr.GetLogDir()
}

// UninstallVersion deletes an installed SDK version.
func (a *App) UninstallVersion(sdkType string, version string) error {
	err := a.withOpLock(func() error { return a.storageMgr.UninstallVersion(sdkType, version) })
	logOp(fmt.Sprintf("UninstallVersion(%s, %s)", sdkType, version), err)
	return err
}

// GetStorageInfo reports per-SDK disk usage.
func (a *App) GetStorageInfo() []storage.StorageInfo {
	logCall("GetStorageInfo")
	return a.storageMgr.GetStorageInfo()
}

// GetTmpCacheSize reports the temp cache size in bytes.
func (a *App) GetTmpCacheSize() int64 {
	logCall("GetTmpCacheSize")
	return a.storageMgr.GetTmpCacheSize()
}

// CleanTmpCache empties the temp cache directory.
func (a *App) CleanTmpCache() error {
	err := a.withOpLock(func() error { return a.storageMgr.CleanTmpCache() })
	logOp("CleanTmpCache", err)
	return err
}

// CleanInactiveVersions removes all non-active versions of an SDK.
func (a *App) CleanInactiveVersions(sdkType string) error {
	err := a.withOpLock(func() error { return a.storageMgr.CleanInactiveVersions(sdkType) })
	logOp(fmt.Sprintf("CleanInactiveVersions(%s)", sdkType), err)
	return err
}

// GetDefaultInstallPath returns the default install path.
func (a *App) GetDefaultInstallPath() string {
	logCall("GetDefaultInstallPath")
	return a.storageMgr.GetDefaultInstallPath()
}

// GetInstallPath returns the current install path.
func (a *App) GetInstallPath() string {
	logCall("GetInstallPath")
	return a.storageMgr.GetInstallPath()
}

// MigrateInstallPath moves the SVC install to a new directory.
func (a *App) MigrateInstallPath(newPath string) error {
	err := a.withOpLock(func() error { return a.storageMgr.MigrateInstallPath(newPath) })
	logOp(fmt.Sprintf("MigrateInstallPath(%s)", newPath), err)
	return err
}

// GetAppInfo returns the embedded about.json metadata.
func (a *App) GetAppInfo() update.AppInfo {
	logCall("GetAppInfo")
	return a.appInfo
}

// CheckUpdate queries the release endpoint for a newer stable version.
func (a *App) CheckUpdate() (update.UpdateInfo, error) {
	info, err := a.updater.CheckUpdate()
	logOp("CheckUpdate", err)
	return info, err
}

// DownloadUpdate fetches the update asset and verifies its checksum.
func (a *App) DownloadUpdate(downloadURL, expectedSha256 string) error {
	err := a.updater.DownloadUpdate(downloadURL, expectedSha256)
	logOp(fmt.Sprintf("DownloadUpdate(%s)", downloadURL), err)
	return err
}

// ApplyUpdate swaps in the downloaded update and restarts.
//
// Relaunch is true here and stays true for the GUI: the window Quit is about
// to close has to come back, or "update installed" ends with the application
// simply gone. The CLI passes false, because a terminal command that opens a
// window when it finishes is not a command.
func (a *App) ApplyUpdate() error {
	err := a.withOpLock(func() error { return a.updater.ApplyUpdate(update.ApplyOptions{Relaunch: true}) })
	logOp("ApplyUpdate", err)
	return err
}

// RollbackUpdate restores the previous binary from the .bak backup and
// restarts, for the same reason ApplyUpdate does.
func (a *App) RollbackUpdate() error {
	err := a.withOpLock(func() error { return a.updater.RollbackUpdate(update.ApplyOptions{Relaunch: true}) })
	logOp("RollbackUpdate", err)
	return err
}

// HasUpdateBackup reports whether a rollback backup (.bak) exists for the
// current binary. The frontend disables the rollback button when false so a
// click can never surface the "no backup found" error.
func (a *App) HasUpdateBackup() bool {
	logCall("HasUpdateBackup")
	if a.updater == nil {
		return false
	}
	return a.updater.HasBackup()
}

// GetPackageManagers lists the package managers available for an SDK.
func (a *App) GetPackageManagers(sdkType string) []sdk.PackageManagerInfo {
	logCall(fmt.Sprintf("GetPackageManagers(%s)", sdkType))
	return a.pkgmgrSvc.GetPackageManagers(sdkType)
}

// InstallPackageManager installs a package manager (yarn/pnpm/...).
func (a *App) InstallPackageManager(name string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.InstallPackageManager(name) })
	logOp(fmt.Sprintf("InstallPackageManager(%s)", name), err)
	return err
}

// UpdatePackageManager updates a package manager to the latest version.
func (a *App) UpdatePackageManager(name string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.UpdatePackageManager(name) })
	logOp(fmt.Sprintf("UpdatePackageManager(%s)", name), err)
	return err
}

// GetNpmRegistry returns the active Node.js installation's npm registry.
func (a *App) GetNpmRegistry() (string, error) {
	reg, err := a.pkgmgrSvc.GetNpmRegistry()
	logOp("GetNpmRegistry", err)
	return reg, err
}

// SetNpmRegistry sets the npm registry (persisted to the user-level ~/.npmrc).
func (a *App) SetNpmRegistry(url string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.SetNpmRegistry(url) })
	logOp(fmt.Sprintf("SetNpmRegistry(%s)", url), err)
	return err
}

// GetGlobalPackages lists globally installed npm packages of the active Node.js.
func (a *App) GetGlobalPackages(sdkType string) ([]sdk.GlobalPackage, error) {
	pkgs, err := a.pkgmgrSvc.GetGlobalPackages(sdkType)
	logOp(fmt.Sprintf("GetGlobalPackages(%s)", sdkType), err)
	return pkgs, err
}

// InstallGlobalPackage installs an npm package globally.
func (a *App) InstallGlobalPackage(name string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.InstallGlobalPackage(name) })
	logOp(fmt.Sprintf("InstallGlobalPackage(%s)", name), err)
	return err
}

// UninstallGlobalPackage removes a globally installed npm package.
func (a *App) UninstallGlobalPackage(name string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.UninstallGlobalPackage(name) })
	logOp(fmt.Sprintf("UninstallGlobalPackage(%s)", name), err)
	return err
}

// UpdateGlobalPackage updates a global npm package to the latest version.
func (a *App) UpdateGlobalPackage(name string) error {
	err := a.withOpLock(func() error { return a.pkgmgrSvc.UpdateGlobalPackage(name) })
	logOp(fmt.Sprintf("UpdateGlobalPackage(%s)", name), err)
	return err
}

// GetAllSdkStatus returns the local status of every known SDK.
func (a *App) GetAllSdkStatus() []sdk.SdkStatus {
	logCall("GetAllSdkStatus")
	if a.installerSvc == nil {
		return nil
	}
	return a.installerSvc.GetAllSdkStatus()
}

// GetSdkStatus returns the local status of one SDK.
func (a *App) GetSdkStatus(sdkType string) (*sdk.SdkStatus, error) {
	if a.installerSvc == nil {
		logOp(fmt.Sprintf("GetSdkStatus(%s)", sdkType), errUninitialized)
		return nil, errUninitialized
	}
	st, err := a.installerSvc.GetSdkStatus(sdkType)
	logOp(fmt.Sprintf("GetSdkStatus(%s)", sdkType), err)
	return st, err
}

// CheckSystemConflicts reports system PATH/env conflicts for an SDK.
func (a *App) CheckSystemConflicts(sdkType string) ([]string, error) {
	if a.installerSvc == nil {
		return nil, errUninitialized
	}
	conflicts, err := a.installerSvc.CheckSystemConflicts(sdkType)
	logOp(fmt.Sprintf("CheckSystemConflicts(%s)", sdkType), err)
	return conflicts, err
}

// GetRemoteVersions returns the installable versions of an SDK.
func (a *App) GetRemoteVersions(sdkType string) ([]sdk.VersionInfo, error) {
	if a.installerSvc == nil {
		logOp(fmt.Sprintf("GetRemoteVersions(%s)", sdkType), errUninitialized)
		return nil, errUninitialized
	}
	versions, err := a.installerSvc.GetRemoteVersions(sdkType)
	logOp(fmt.Sprintf("GetRemoteVersions(%s)", sdkType), err)
	return versions, err
}

// InstallSdk downloads, verifies and installs an SDK version.
func (a *App) InstallSdk(sdkType string, version string) error {
	if a.installerSvc == nil {
		logOp(fmt.Sprintf("InstallSdk(%s, %s)", sdkType, version), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.installerSvc.InstallSdk(sdkType, version) })
	logOp(fmt.Sprintf("InstallSdk(%s, %s)", sdkType, version), err)
	return err
}

// CancelInstall requests cancellation of an in-flight install.
func (a *App) CancelInstall(sdkType string) {
	logCall(fmt.Sprintf("CancelInstall(%s)", sdkType))
	if a.installerSvc != nil {
		a.installerSvc.CancelInstall(sdkType)
	}
}

// GetInstallDir returns the install directory of an SDK.
func (a *App) GetInstallDir(sdkType string) string {
	logCall(fmt.Sprintf("GetInstallDir(%s)", sdkType))
	if a.installerSvc == nil {
		return ""
	}
	return a.installerSvc.GetInstallDir(sdkType)
}

// SwitchVersion activates an installed SDK version.
func (a *App) SwitchVersion(sdkType string, version string) error {
	if a.installerSvc == nil {
		logOp(fmt.Sprintf("SwitchVersion(%s, %s)", sdkType, version), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.installerSvc.SwitchVersion(sdkType, version) })
	logOp(fmt.Sprintf("SwitchVersion(%s, %s)", sdkType, version), err)
	return err
}

// GetSdkDownloadURL resolves the download URL of an SDK version.
func (a *App) GetSdkDownloadURL(sdkType string, version string) (string, error) {
	if a.installerSvc == nil {
		return "", errUninitialized
	}
	url, err := a.installerSvc.GetSdkDownloadURL(sdkType, version)
	logOp(fmt.Sprintf("GetSdkDownloadURL(%s, %s)", sdkType, version), err)
	return url, err
}

// DetectPathVersion detects the version of an SDK found on the system PATH.
func (a *App) DetectPathVersion(sdkType string) string {
	logCall(fmt.Sprintf("DetectPathVersion(%s)", sdkType))
	if a.installerSvc == nil {
		return ""
	}
	return a.installerSvc.DetectPathVersion(sdkType)
}

// SelectLocalFile opens a file dialog to pick an SDK archive.
func (a *App) SelectLocalFile() (string, error) {
	if a.importerSvc == nil {
		return "", errUninitialized
	}
	path, err := a.importerSvc.SelectLocalFile()
	logOp("SelectLocalFile", err)
	return path, err
}

// SelectLocalDir opens a directory dialog to pick an SDK directory.
func (a *App) SelectLocalDir() (string, error) {
	if a.importerSvc == nil {
		return "", errUninitialized
	}
	path, err := a.importerSvc.SelectLocalDir()
	logOp("SelectLocalDir", err)
	return path, err
}

// ImportLocalSdk imports an SDK from a local archive or directory.
func (a *App) ImportLocalSdk(sdkType string, localPath string) error {
	if a.importerSvc == nil {
		logOp(fmt.Sprintf("ImportLocalSdk(%s)", sdkType), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.importerSvc.ImportLocalSdk(sdkType, localPath) })
	logOp(fmt.Sprintf("ImportLocalSdk(%s, %s)", sdkType, localPath), err)
	return err
}

// ImportSdk imports an SDK from an external directory.
func (a *App) ImportSdk(externalPath string, sdkType string) error {
	if a.importerSvc == nil {
		logOp(fmt.Sprintf("ImportSdk(%s)", sdkType), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.importerSvc.ImportSdk(externalPath, sdkType) })
	logOp(fmt.Sprintf("ImportSdk(%s, %s)", externalPath, sdkType), err)
	return err
}

// ImportPathSdk imports an SDK detected on the system PATH.
func (a *App) ImportPathSdk(sdkType string) error {
	if a.importerSvc == nil {
		logOp(fmt.Sprintf("ImportPathSdk(%s)", sdkType), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.importerSvc.ImportPathSdk(sdkType) })
	logOp(fmt.Sprintf("ImportPathSdk(%s)", sdkType), err)
	return err
}

// --- project-scoped versions (.svc.toml) -------------------------------------
//
// The Projects page is the window's half of the same service `svc use` and
// `svc project` drive: internal/project owns the parsing, the resolution and
// every write, so a pin set in the window is byte-identical to one set in a
// terminal and vice versa. The pins themselves live in each repository's
// .svc.toml; ~/.svc/projects.json holds only the registered paths.

// GetProjects returns every registered project, each resolved against the
// global configuration. Read-only, so it takes no lock.
func (a *App) GetProjects() ([]project.View, error) {
	if a.projects == nil {
		logOp("GetProjects", errUninitialized)
		return nil, errUninitialized
	}
	views, err := a.projects.Projects()
	logOp("GetProjects", err)
	if views == nil {
		views = []project.View{}
	}
	return views, err
}

// AddProject registers an existing directory for the Projects page. It only
// registers: nothing is written inside the directory, and the .svc.toml (if
// any) appears the first time a pin is set.
func (a *App) AddProject(dir string) error {
	if a.projects == nil {
		logOp("AddProject", errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.projects.Register(dir) })
	logOp(fmt.Sprintf("AddProject(%s)", dir), err)
	return err
}

// RemoveProject unregisters a project. The .svc.toml in the repository is
// left alone -- it is the project's file, not ours to delete.
func (a *App) RemoveProject(dir string) error {
	if a.projects == nil {
		logOp("RemoveProject", errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error { return a.projects.Unregister(dir) })
	logOp(fmt.Sprintf("RemoveProject(%s)", dir), err)
	return err
}

// PruneProjects unregisters every project whose directory no longer exists
// and returns the paths it removed. It is the Projects page's "clean up"
// action: `svc use` registers the directory it pins, so a repository that was
// later deleted or moved otherwise leaves a registration pointing at nothing.
// A project whose directory is still there is never touched, however broken
// its .svc.toml is.
func (a *App) PruneProjects() ([]string, error) {
	if a.projects == nil {
		logOp("PruneProjects", errUninitialized)
		return nil, errUninitialized
	}
	var removed []string
	err := a.withOpLock(func() error {
		var perr error
		removed, perr = a.projects.PruneMissing()
		return perr
	})
	logOp("PruneProjects", err)
	if removed == nil {
		removed = []string{}
	}
	return removed, err
}

// SetProjectPin writes sdkType = version into the project's .svc.toml.
//
// The version must already be installed, the same rule `svc use` enforces:
// pinning is never a download. The check runs inside the lock so it cannot go
// stale between the check and the write.
func (a *App) SetProjectPin(dir, sdkType, version string) error {
	if a.projects == nil || a.installerSvc == nil {
		logOp(fmt.Sprintf("SetProjectPin(%s, %s)", sdkType, version), errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error {
		status, err := a.installerSvc.GetSdkStatus(sdkType)
		if err != nil {
			return err
		}
		if !slices.Contains(status.InstalledVersions, version) {
			return apperr.New(apperr.VersionDirMissing, map[string]string{"version": version})
		}
		_, err = a.projects.SetPin(dir, sdkType, version)
		return err
	})
	logOp(fmt.Sprintf("SetProjectPin(%s, %s, %s)", dir, sdkType, version), err)
	return err
}

// UnsetProjectPin removes one pin from the project's .svc.toml, so that SDK
// falls back to the globally active version.
func (a *App) UnsetProjectPin(dir, sdkType string) error {
	if a.projects == nil {
		logOp("UnsetProjectPin", errUninitialized)
		return errUninitialized
	}
	err := a.withOpLock(func() error {
		_, _, err := a.projects.UnsetPin(dir, sdkType)
		return err
	})
	logOp(fmt.Sprintf("UnsetProjectPin(%s, %s)", dir, sdkType), err)
	return err
}
