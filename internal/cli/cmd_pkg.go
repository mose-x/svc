package cli

import (
	"github.com/spf13/cobra"

	"svc/internal/sdk"
)

// The package-manager half of `svc pkg`: the cards the GUI's detail panel
// renders for one SDK, and the two operations each card offers.
//
// Everything in this file and in cmd_npm.go is a port of DetailPanel's
// package-managers section (fetchPackageManagers, handlePmInstall,
// handlePmUpdate) plus the Node.js settings modal it opens, whose two halves --
// NpmRegistrySection and GlobalPackagesSection -- are the `registry` and
// `global` subcommands.
//
// One deliberate departure from the command table in note/cli-design.md §4.2:
// the npm-scoped commands are `svc pkg registry` and `svc pkg global`, not
// `svc npm ...`. §4.6 forbids a subcommand named after a binary an SDK
// installs, and `npm` is exactly that -- a Node.js release ships npm, the shim
// manager therefore creates a shim by that name, and
// TestNoCommandNameCollidesWithAnSdkBinary fails the build if a root command
// shadows one. Keeping the npm-scoped commands under `pkg` also answers the
// question two group names would split: `svc pkg --help` lists the managers,
// the registry and the global packages together, which is the one panel the
// GUI shows them in.
//
// The whole group bootstraps at LevelRead, the mutating commands included.
// LevelWrite is the level permitted to edit the shell rc file and the Windows
// registry PATH, and nothing in internal/pkgmgr does either, nor does it write
// any other svc file: it runs package managers against the active SDK and lets
// them write where they have always written (~/.npmrc and the node prefix).
// LevelWrite would also run EnsureSetup and empty the download cache on the way
// in, which is a side effect no command here has a reason to want.
//
// The four mutations still take the operation lock. `npm install -g` writes
// inside <svc>/nodejs/<version>/, which is the same tree `svc uninstall`
// deletes and `svc switch` repoints, and a lock that only covered svc's own
// config files would leave that race open.

// PackageResult is what a mutating `svc pkg` command reports through --json.
//
// Neither of the two envelopes this package already has fits. MutationResult's
// SdkType/Version/Active fields describe one version of an SDK becoming the
// active one, and nothing here changes what is active; CleanResult counts what
// disappeared, and nothing here is counted. So the group has its own
// three-field envelope: which operation ran, which kind of thing it ran on,
// and the name of that thing.
type PackageResult struct {
	// Action is the operation: install, update or uninstall.
	Action string `json:"action"`
	// Target says which of the two kinds of package the action was about, so a
	// consumer never has to infer it from the command line it happened to run.
	Target string `json:"target"`
	// Name is the package manager or the npm package, spelled the way the user
	// spelled it: the service is what decides whether that name means
	// anything, and echoing it back is how a script confirms what was acted on.
	Name string `json:"name"`
}

// actionUpdate is the one Action value this group adds to the set
// MutationResult defined -- no SDK-lifecycle command updates in place, so the
// word was not taken. install and uninstall reuse those constants rather than
// defining identical ones.
const actionUpdate = "update"

// The PackageResult.Target values.
const (
	// pkgTargetManager is a package manager: npm, yarn, composer, pip.
	pkgTargetManager = "package-manager"
	// pkgTargetGlobal is one globally installed npm package.
	pkgTargetGlobal = "global-package"
)

// reportPackage writes one PackageResult and the sentence that belongs with
// it. Every caller passes a `detail.*` key for that sentence, because each of
// them is a toast the GUI already shows; a CLI that grew its own wording for
// "yarn installed successfully" is a CLI that can drift from the window.
func (r *runner) reportPackage(result PackageResult, summary string) error {
	if err := r.printer.JSON(result); err != nil {
		return err
	}
	r.printLine("%s", summary)
	return nil
}

// emptyManagers is emptyIfNil for the package-manager list. GetPackageManagers
// returns nil both for an SDK it has no cards for and for one with no active
// version, and `null` on the result stream is a shape every consumer would
// have to defend against for no reason.
func emptyManagers(managers []sdk.PackageManagerInfo) []sdk.PackageManagerInfo {
	if managers == nil {
		return []sdk.PackageManagerInfo{}
	}
	return managers
}

func (r *runner) newPkgCommand() *cobra.Command {
	pkg := &cobra.Command{
		Use:   "pkg",
		Short: r.T("cli.pkg.pkg.short", nil),
		Long:  r.T("cli.pkg.pkg.long", nil),
	}
	pkg.AddCommand(
		r.newPkgListCommand(),
		r.newPkgInstallCommand(),
		r.newPkgUpdateCommand(),
		r.newRegistryCommand(),
		r.newGlobalCommand(),
	)
	return pkg
}

func (r *runner) newPkgListCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "list <sdk>",
		Short:             r.T("cli.pkg.list.short", nil),
		Long:              r.T("cli.pkg.list.long", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.sdkThenNothing,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			kind, err := r.resolveSdk(core, args[0])
			if err != nil {
				return err
			}
			managers := core.PkgMgr.GetPackageManagers(string(kind))
			if err := r.printer.JSON(emptyManagers(managers)); err != nil {
				return err
			}
			r.printPackageManagers(kind, managers)
			// The reason an empty list is empty is worth one line, and it is a
			// note rather than a result: a pipe asked for the managers and got
			// an empty array, which is the whole answer.
			if len(managers) == 0 && core.Home.Cfg.GetActiveVersion(string(kind)) == "" {
				r.printer.Note("%s", r.printer.T("cli.noActiveVersion",
					map[string]string{"sdk": sdk.SdkDisplayName(kind)}))
			}
			return nil
		},
	}
}

func (r *runner) printPackageManagers(kind sdk.SdkType, managers []sdk.PackageManagerInfo) {
	if len(managers) == 0 {
		r.printLine("%s", r.printer.T("cli.noPackageManagers",
			map[string]string{"sdk": sdk.SdkDisplayName(kind)}))
		return
	}
	table := Table{
		Columns: []Column{
			{Header: r.printer.T("detail.packageManagers", nil)},
			{Header: r.printer.T("cli.columnVersion", nil)},
			{Header: r.printer.T("cli.columnState", nil)},
		},
	}
	for _, manager := range managers {
		version, state := placeholderNone, r.printer.T("cli.stateNotInstalled", nil)
		if manager.Installed {
			version, state = manager.Version, r.printer.T("detail.installed", nil)
			if version == "" {
				version = placeholderNone
			}
		}
		table.Rows = append(table.Rows, []string{manager.Name, version, state})
	}
	r.printer.Table(table)
}

func (r *runner) newPkgInstallCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "install <name>",
		Short:             r.T("cli.pkg.install.short", nil),
		Long:              r.T("cli.pkg.install.long", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.noFileCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			core, err := r.readCore()
			if err != nil {
				return err
			}
			err = r.withOpLock(core, func() error {
				return core.PkgMgr.InstallPackageManager(name)
			})
			if err != nil {
				return err
			}
			return r.reportPackage(
				PackageResult{Action: actionInstall, Target: pkgTargetManager, Name: name},
				r.printer.T("detail.pmInstallSuccess", map[string]string{"name": name}),
			)
		},
	}
}

func (r *runner) newPkgUpdateCommand() *cobra.Command {
	return &cobra.Command{
		Use:               "update <name>",
		Short:             r.T("cli.pkg.update.short", nil),
		Long:              r.T("cli.pkg.update.long", nil),
		Args:              r.exactArgs(1),
		ValidArgsFunction: r.noFileCompletion,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			core, err := r.readCore()
			if err != nil {
				return err
			}
			err = r.withOpLock(core, func() error {
				return core.PkgMgr.UpdatePackageManager(name)
			})
			if err != nil {
				return err
			}
			return r.reportPackage(
				PackageResult{Action: actionUpdate, Target: pkgTargetManager, Name: name},
				r.printer.T("detail.pmUpdateSuccess", map[string]string{"name": name}),
			)
		},
	}
}
