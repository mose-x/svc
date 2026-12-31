package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"svc/internal/cli"
	"svc/internal/config"
	"svc/internal/gui"
	"svc/internal/logger"
	"svc/internal/shim"
	"svc/internal/shimmanager"
	"svc/internal/update"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
)

// The root package holds only entry wiring and go:embed glue: an embed can
// only reach files inside its own directory tree, and frontend/ and about.json
// sit at the repo root. Everything else lives under internal/ (guarded by
// internal/packaging/repo_layout_test.go).

//go:embed all:frontend/dist
var assets embed.FS

//go:embed about.json
var aboutJSON []byte

// appIconPNG is the icon the Linux window hands to GTK (options.Linux.Icon).
// It is the SAME rounded white-background tile the macOS bundle, the Linux
// .desktop/hicolor icons, the Windows exe/installer icons and the user-level
// desktop entry all use -- one artwork, embedded once here and once in
// internal/shimmanager (a guard test compares the two bytes). Linux has no
// bundle resource to load it from, so the window/taskbar icon must be handed
// to Wails explicitly; without it the running window shows a generic icon even
// though the installed .desktop entry has the right one.
//
//go:embed internal/shimmanager/desktop-icon.png
var appIconPNG []byte

func main() {
	// 1. If invoked as a shim (argv[0] is a known SDK command name), run the
	//    shim: it looks up the real binary and execs it.
	if shim.IsShimMode() {
		shim.Run()
		return
	}

	// An argv0 that names no registered shim command must never fall through
	// to the svc CLI: `ruff --version` printing svc's version with exit 0 is a
	// silent fake success (shim gap report P4). Refuse before dispatch.
	if name, ok := shim.UnregisteredShimCommand(); ok {
		fmt.Fprintln(os.Stderr, cli.ShimUnknownCommandMessage(cliCatalogs(), name, readSettingsLang()))
		os.Exit(1)
	}

	// 2. Everything else is decided by cli.Dispatch: the four commands that
	//    predate the CLI keep their original code path and their original
	//    output, the command tree gets the rest, and no arguments at all still
	//    launches the GUI.
	switch cli.Dispatch(os.Args[1:], os.Args[0]) {
	case cli.KindLegacyInit:
		runInitCLI()
	case cli.KindLegacyVersion:
		printVersion()
	case cli.KindCommand:
		os.Exit(cli.Execute(cli.ExecuteInput{
			Args:              os.Args[1:],
			Catalogs:          cliCatalogs(),
			AboutJSON:         aboutJSON,
			Stdin:             os.Stdin,
			Stdout:            os.Stdout,
			Stderr:            os.Stderr,
			SettingsLang:      readSettingsLang,
			NotifyStateChange: bumpStateRev,
		}))
	default:
		runGUI()
	}
}

// runGUI launches the Wails application. It stays the default for `svc` with no
// arguments, which is the one behaviour of the original dispatcher that the CLI
// must not change.
func runGUI() {
	// Linux: fix WM_CLASS before GTK initializes the window (see
	// gui.SetLinuxProgramName); wails' own ProgramName option lands too late.
	gui.SetLinuxProgramName()
	// macOS: a GUI request from outside an .app bundle (terminal `svc --gui`
	// through the ~/.local/bin symlink) goes through LaunchServices, so the
	// window gets the registered app name and icon instead of argv[0]'s
	// lowercase basename. Falls through to an in-process launch if `open`
	// fails (e.g. the bundle is not registered).
	if runtime.GOOS == "darwin" && !cli.IsMacBundlePath(os.Args[0]) {
		if openViaLaunchServices() == nil {
			return
		}
	}
	app := gui.NewApp(aboutJSON)

	// The window opens at a modest default, clamped to the real screen once
	// the runtime can query it (gui.ApplyScreenFit), and stays resizable above
	// a minimum; a watcher pulls it back inside a shrinking desktop. A fixed
	// 1200x800 non-resizable window overflowed small displays with no remedy.
	w, h := gui.InitialWindowSize()
	minW, minH := gui.MinWindowSize()

	err := wails.Run(&options.App{
		Title:            "SVC",
		Width:            w,
		Height:           h,
		MinWidth:         minW,
		MinHeight:        minH,
		BackgroundColour: gui.BackgroundColour(app),
		// Disallow a second instance: a duplicate launch would open a second
		// window over the first. The lock is held for the process lifetime on
		// all platforms (win/mac/linux).
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "svc"},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		// Linux identity: without ProgramName the WM_CLASS falls back to
		// argv[0] ("svc", lowercase) and the taskbar cannot match the
		// .desktop entry (StartupWMClass=SVC); without Icon the running
		// window shows a generic icon. WebviewGpuPolicy stays Never: a nil
		// Linux options used to imply it (wails issue 2977), and the zero
		// value of a non-nil struct would silently switch to Always.
		Linux: &linux.Options{
			ProgramName:      "SVC",
			Icon:             appIconPNG,
			WebviewGpuPolicy: linux.WebviewGpuPolicyNever,
		},
		OnStartup:  app.Startup,
		OnShutdown: app.Shutdown,
		Bind: []interface{}{
			app,
		},
	})

	if err != nil {
		// L2: use fmt.Fprintf(os.Stderr, ...) instead of the builtin println,
		// matching the error-reporting style used elsewhere in this file and
		// giving a guaranteed, formatted stderr message.
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

// openViaLaunchServices asks `open` to launch the app bundle. When the
// running binary lives inside a bundle, that exact bundle is opened;
// otherwise LaunchServices resolves the registered "svc" application.
func openViaLaunchServices() error {
	target := "svc"
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		if bundle := cli.AppBundleRoot(exe); bundle != "" {
			target = bundle
		}
	}
	cmd := exec.Command("open", "-a", target)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// bumpStateRev tells a running GUI that the shared on-disk state changed.
// state.rev lives at the fixed <home>/.svc like settings.json; if that dir
// does not exist no GUI has ever run here, so there is nothing to notify.
func bumpStateRev() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, ".svc")
	if _, err := os.Stat(dir); err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(dir, "state.rev"), []byte(fmt.Sprintf("%d\n", time.Now().UnixNano())), 0644)
}

// readSettingsLang reads the saved language for help text, which cobra answers
// before any SVC home is opened. One fixed-path JSON read, no services: the
// shim runtime's settings.json location is the same fixed <home>/.svc path.
func readSettingsLang() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".svc", "settings.json"))
	if err != nil {
		return ""
	}
	var s struct {
		Language string `json:"language"`
	}
	if json.Unmarshal(data, &s) != nil {
		return ""
	}
	return s.Language
}

// runInitCLI performs one-time shim setup from the command line.
// It creates the shims directory, installs the shim binary, and adds the
// single .svc.rc source line to the user's shell config (or registry PATH on
// Windows). After running "svc init", the user only needs to open a new shell.
func runInitCLI() {
	cfg, err := config.NewConfig()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to initialize config: %v\n", err)
		os.Exit(1)
	}

	// Honour a custom install path saved in settings.json. settings.json lives
	// at the fixed <home>/.svc location regardless of any custom install path
	// -- the shim runtime reads it from there to discover that path -- so this
	// is HomeDir(), not SvcDir(). With SvcDir() the manager looked in
	// ~/.svc/.svc/ for a default install and silently ignored every custom one.
	sm := config.NewSettingsManager(cfg.HomeDir())
	if s := sm.Get(); s.InstallPath != "" {
		cfg.SetSvcDir(s.InstallPath)
	}

	logger.Init(cfg.SvcDir())

	mgr := shimmanager.New(cfg)
	if err := mgr.EnsureSetup(); err != nil {
		fmt.Fprintf(os.Stderr, "Setup failed: %v\n", err)
		os.Exit(1)
	}
	if err := sm.RecordAppPath(); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not record app path: %v\n", err)
	}

	fmt.Println("SVC shims setup complete.")
	fmt.Printf("  SVC home:  %s\n", cfg.SvcDir())
	fmt.Printf("  Shims dir: %s\n", cfg.ShimsDir())
	fmt.Printf("  RC file:   %s\n", cfg.RcFilePath())
	fmt.Println()
	fmt.Println("Open a new terminal window, then install/switch SDKs from the app.")
}

func printVersion() {
	info := update.ParseAppInfo(aboutJSON)
	if info.Version == "" {
		fmt.Fprintln(os.Stdout, "svc 0.1.0")
		return
	}
	fmt.Fprintf(os.Stdout, "svc %s\n", info.Version)
}
