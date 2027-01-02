package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"svc/internal/appcore"
	"svc/internal/apperr"
	"svc/internal/project"
	"svc/internal/sdk"
)

// Project-scoped versions: `svc use` writes a pin into the project's
// .svc.toml, `svc project` manages the registry the GUI lists, and the
// --project flag on the read commands answers "what does THIS directory
// resolve to" instead of "what is the global configuration".
//
// The split is deliberate. Without --project every read command keeps its
// global meaning, so existing scripts that parse `svc current nodejs` see the
// same answer they always did; the pin only takes over when the caller asks
// for the project view. What keeps the two from looking like a contradiction
// is the note `noteProjectContext` writes to stderr at a terminal: "this
// directory is governed by /repo/.svc.toml (nodejs=20.11.0)".

// The Action values UseResult reports.
const (
	actionUsePin   = "pin"
	actionUseUnset = "unset"
)

// The Warning tokens UseResult reports.
const warningNotPinned = "not-pinned"

// UseResult is what `svc use` reports through --json for a project pin.
// `--global` is `svc switch` under another name and reports its MutationResult.
type UseResult struct {
	// Action is "pin" or "unset".
	Action string `json:"action"`
	// SdkType is the resolved identifier, never the spelling the user typed.
	SdkType string `json:"sdkType"`
	// Version is the pinned version; empty for an unset or a not-pinned no-op.
	Version string `json:"version,omitempty"`
	// Project is the directory whose .svc.toml the command wrote.
	Project string `json:"project"`
	// File is that .svc.toml.
	File string `json:"file"`
	// Warning is a stable machine token for a success that is not a plain
	// success: "not-pinned" means --unset found nothing to remove.
	Warning string `json:"warning,omitempty"`
}

// ProjectChangeResult is what `svc project add|remove` reports.
type ProjectChangeResult struct {
	// Action is "add" or "remove".
	Action string `json:"action"`
	// Project is the absolute directory that was registered or unregistered.
	Project string `json:"project"`
}

// ProjectPruneResult is what `svc project prune` reports: the one action and
// every directory it unregistered, in registration order. Removed is always
// an array, never null, so a consumer can iterate it unconditionally.
type ProjectPruneResult struct {
	// Action is always "prune".
	Action string `json:"action"`
	// Removed lists the registrations that were dropped.
	Removed []string `json:"removed"`
}

func (r *runner) newUseCommand() *cobra.Command {
	var flags useFlags
	command := &cobra.Command{
		Use:               "use <sdk> [<version>]",
		Short:             r.T("cli.use.short", nil),
		Long:              r.T("cli.use.long", nil),
		Args:              r.rangeArgs(1, 2),
		ValidArgsFunction: r.sdkThenNothing,
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.runUse(cmd, flags, args)
		},
	}
	command.Flags().BoolVar(&flags.global, "global", false, r.T("cli.use.flag.global", nil))
	command.Flags().BoolVar(&flags.unset, "unset", false, r.T("cli.use.flag.unset", nil))
	command.Flags().StringVar(&flags.project, "project", "", r.T("cli.use.flag.project", nil))
	return command
}

// useFlags are the flags `svc use` owns.
type useFlags struct {
	global  bool
	unset   bool
	project string
}

// runUse is the body of `svc use`.
func (r *runner) runUse(cmd *cobra.Command, flags useFlags, args []string) error {
	if flags.global {
		// --global is `svc switch`: the global scope is the one switch owns,
		// and use only spells it out. A project-only flag alongside it is a
		// usage mistake, not something to silently ignore.
		if flags.unset || flags.project != "" {
			return r.usageError(cmd, errors.New("--global cannot be combined with --unset or --project"))
		}
		if len(args) != 2 {
			return r.usageError(cmd, errors.New("--global needs a version: svc use <sdk> <version> --global"))
		}
		return r.runSwitch(args[0], args[1])
	}
	if flags.unset && len(args) != 1 {
		return r.usageError(cmd, errors.New("--unset takes no version: svc use <sdk> --unset"))
	}
	if !flags.unset && len(args) != 2 {
		return r.usageError(cmd, errors.New("missing version: svc use <sdk> <version>"))
	}

	core, err := r.writeCore()
	if err != nil {
		return err
	}
	kind, err := r.resolveSdk(core, args[0])
	if err != nil {
		return err
	}
	projectDir, err := r.resolveProjectDir(core, flags.project)
	if err != nil {
		return err
	}
	if flags.unset {
		return r.runUseUnset(core, kind, projectDir)
	}
	return r.runUsePin(core, kind, args[1], projectDir)
}

// resolveProjectDir decides which directory a pin write targets: --project
// when given (an existing directory), otherwise the project governing the
// working directory -- the nearest .svc.toml's directory, or the working
// directory itself when none exists yet. $HOME is refused either way.
func (r *runner) resolveProjectDir(core *appcore.Core, flag string) (string, error) {
	if flag != "" {
		abs, err := filepath.Abs(flag)
		if err != nil {
			return "", err
		}
		abs = filepath.Clean(abs)
		if sameDir(abs, core.Home.Cfg.HomeDir()) {
			return "", apperr.New(apperr.ProjectHomeRefused, nil)
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return "", apperr.New(apperr.PathNotExist, map[string]string{"path": flag})
		}
		return project.Canonical(abs), nil
	}
	cwd := r.cwd()
	if cwd == "" {
		return "", errors.New("cannot determine the working directory")
	}
	dir, err := core.Projects.ProjectDirFor(cwd)
	if err != nil {
		return "", err
	}
	// Report the directory the registry stores: on macOS /tmp is a symlink to
	// /private/tmp, and a message naming one spelling while the window lists
	// the other reads as two different projects.
	return project.Canonical(dir), nil
}

// runUsePin writes one pin into the project's .svc.toml.
func (r *runner) runUsePin(core *appcore.Core, kind sdk.SdkType, version, projectDir string) error {
	// The version must already be installed: `use` never downloads, exactly
	// like `switch`. The refusal carries the same marker (exit 3) and the note
	// beside it says which command would do the install.
	if err := core.Installer.ExternalManagerRefusal(string(kind)); err != nil {
		return err
	}
	status, err := core.Installer.GetSdkStatus(string(kind))
	if err != nil {
		return err
	}
	if err := requireInstalled(status, version); err != nil {
		r.printer.Note("%s", r.printer.T("cli.use.installHint", map[string]string{
			"sdk":     string(kind),
			"version": version,
		}))
		return err
	}
	file := filepath.Join(projectDir, project.FileName)
	if err := r.confirmMutation(
		r.printer.T("project.confirmPin", map[string]string{
			"sdk":     status.DisplayName,
			"version": version,
			"file":    file,
		}),
		r.printer.T("project.confirmPinDesc", nil),
	); err != nil {
		return err
	}
	if err := r.withOpLock(core, func() error {
		_, err := core.Projects.SetPin(projectDir, string(kind), version)
		return err
	}); err != nil {
		return err
	}
	return r.reportUse(UseResult{
		Action:  actionUsePin,
		SdkType: string(kind),
		Version: version,
		Project: projectDir,
		File:    file,
	}, r.printer.T("project.pinSuccess", map[string]string{
		"sdk":     status.DisplayName,
		"version": version,
		"file":    file,
	}))
}

// runUseUnset removes one pin. Removing a pin that is not there is reported as
// a warning and still exits 0, the same way `switch` treats the version that
// is already active: the state the caller asked for already holds.
func (r *runner) runUseUnset(core *appcore.Core, kind sdk.SdkType, projectDir string) error {
	file := filepath.Join(projectDir, project.FileName)
	pins, err := project.Read(file)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return apperr.New(apperr.PathNotExist, map[string]string{"path": file})
		}
		return err
	}
	display := sdk.SdkDisplayName(kind)
	version, pinned := pins[string(kind)]
	result := UseResult{
		Action:  actionUseUnset,
		SdkType: string(kind),
		Project: projectDir,
		File:    file,
	}
	if !pinned {
		result.Warning = warningNotPinned
		return r.reportUse(result, r.printer.T("project.notPinned", map[string]string{
			"sdk":  display,
			"file": file,
		}))
	}
	if err := r.confirmMutation(
		r.printer.T("project.confirmUnpin", map[string]string{
			"sdk":     display,
			"version": version,
			"file":    file,
		}),
		r.printer.T("project.confirmUnpinDesc", nil),
	); err != nil {
		return err
	}
	if err := r.withOpLock(core, func() error {
		_, _, err := core.Projects.UnsetPin(projectDir, string(kind))
		return err
	}); err != nil {
		return err
	}
	result.Version = version
	return r.reportUse(result, r.printer.T("project.unpinSuccess", map[string]string{
		"sdk":     display,
		"version": version,
		"file":    file,
	}))
}

// reportUse writes one UseResult: the document in JSON mode, the sentence in
// the text modes. A warning sentence is printed next to the summary, the same
// channel `switch` gives its already-active warning.
func (r *runner) reportUse(result UseResult, summary string) error {
	if err := r.printer.JSON(result); err != nil {
		return err
	}
	if summary != "" {
		r.printLine("%s", summary)
	}
	return nil
}

// newProjectCommand builds the `svc project` group: the registry the GUI lists
// and the CLI writes to.
func (r *runner) newProjectCommand() *cobra.Command {
	group := &cobra.Command{
		Use:   "project",
		Short: r.T("cli.project.short", nil),
		Long:  r.T("cli.project.long", nil),
	}
	group.AddCommand(
		r.newProjectListCommand(),
		r.newProjectAddCommand(),
		r.newProjectRemoveCommand(),
		r.newProjectPruneCommand(),
	)
	return group
}

func (r *runner) newProjectListCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   r.T("cli.project.list.short", nil),
		Long:    r.T("cli.project.list.long", nil),
		Args:    r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.readCore()
			if err != nil {
				return err
			}
			views, err := core.Projects.Projects()
			if err != nil {
				return err
			}
			if views == nil {
				views = []project.View{}
			}
			if err := r.printer.JSON(views); err != nil {
				return err
			}
			if len(views) == 0 {
				r.printer.Line("%s", r.printer.T("project.empty", nil))
				return nil
			}
			table := Table{
				Columns: []Column{
					{Header: r.printer.T("project.columnProject", nil)},
					{Header: r.printer.T("cli.project.columnPins", nil)},
				},
			}
			for _, view := range views {
				pins := r.projectPinsCell(view)
				table.Rows = append(table.Rows, []string{view.Path, pins})
				if view.Error != "" {
					table.RowTones = append(table.RowTones, ToneError)
					continue
				}
				table.RowTones = append(table.RowTones, TonePlain)
			}
			r.printer.Table(table)
			for _, view := range views {
				if view.Error != "" {
					r.printer.Note("%s: %s", view.Path, view.Error)
				}
			}
			return nil
		},
	}
}

// projectPinsCell renders a project's pins as one cell: the sorted pin list,
// or the placeholder when the project pins nothing.
func (r *runner) projectPinsCell(view project.View) string {
	if view.Error != "" {
		return placeholderNone
	}
	return orNone(project.FormatPins(view.Pins))
}

func (r *runner) newProjectAddCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "add <directory>",
		Short:   r.T("cli.project.add.short", nil),
		Long:    r.T("cli.project.add.long", nil),
		Args:    r.exactArgs(1),
		Aliases: nil,
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.writeCore()
			if err != nil {
				return err
			}
			dir := args[0]
			abs, err := filepath.Abs(dir)
			if err != nil {
				return err
			}
			abs = filepath.Clean(abs)
			if sameDir(abs, core.Home.Cfg.HomeDir()) {
				return apperr.New(apperr.ProjectHomeRefused, nil)
			}
			info, err := os.Stat(abs)
			if err != nil || !info.IsDir() {
				return apperr.New(apperr.PathNotExist, map[string]string{"path": dir})
			}
			abs = project.Canonical(abs)
			if err := r.confirmMutation(
				r.printer.T("project.confirmAdd", map[string]string{"path": abs}),
				r.printer.T("project.confirmAddDesc", nil),
			); err != nil {
				return err
			}
			if err := r.withOpLock(core, func() error {
				return core.Projects.Register(abs)
			}); err != nil {
				return err
			}
			return r.reportProjectChange(ProjectChangeResult{Action: "add", Project: abs},
				r.printer.T("project.addSuccess", map[string]string{"path": abs}))
		},
	}
}

func (r *runner) newProjectRemoveCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "remove <directory>",
		Aliases: []string{"rm"},
		Short:   r.T("cli.project.remove.short", nil),
		Long:    r.T("cli.project.remove.long", nil),
		Args:    r.exactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.writeCore()
			if err != nil {
				return err
			}
			abs, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			abs = project.Canonical(filepath.Clean(abs))
			if err := r.confirmMutation(
				r.printer.T("project.confirmRemove", map[string]string{"path": abs}),
				r.printer.T("project.confirmRemoveDesc", nil),
			); err != nil {
				return err
			}
			if err := r.withOpLock(core, func() error {
				return core.Projects.Unregister(abs)
			}); err != nil {
				return err
			}
			return r.reportProjectChange(ProjectChangeResult{Action: "remove", Project: abs},
				r.printer.T("project.removeSuccess", map[string]string{"path": abs}))
		},
	}
}

// newProjectPruneCommand is `svc project prune`: unregister every project whose
// directory no longer exists. It is the terminal half of the window's
// "clean up missing projects" button -- `svc use` registers the directory it
// pins, so a repository that is later deleted or moved otherwise leaves a
// registration pointing at nothing.
func (r *runner) newProjectPruneCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "prune",
		Short: r.T("cli.project.prune.short", nil),
		Long:  r.T("cli.project.prune.long", nil),
		Args:  r.noArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			core, err := r.writeCore()
			if err != nil {
				return err
			}
			views, err := core.Projects.Projects()
			if err != nil {
				return err
			}
			missing := 0
			for _, v := range views {
				if v.Missing {
					missing++
				}
			}
			// Nothing to remove is a success that changes nothing: no
			// confirmation, no lock, no write.
			if missing == 0 {
				return r.reportProjectChange(
					ProjectPruneResult{Action: "prune", Removed: []string{}},
					r.printer.T("project.pruneNothing", nil))
			}
			if err := r.confirmMutation(
				r.printer.T("project.confirmPrune", map[string]string{"count": strconv.Itoa(missing)}),
				r.printer.T("project.confirmPruneDesc", nil),
			); err != nil {
				return err
			}
			var removed []string
			if err := r.withOpLock(core, func() error {
				var perr error
				removed, perr = core.Projects.PruneMissing()
				return perr
			}); err != nil {
				return err
			}
			if removed == nil {
				removed = []string{}
			}
			return r.reportProjectChange(
				ProjectPruneResult{Action: "prune", Removed: removed},
				r.printer.T("project.pruneSuccess", map[string]string{"count": strconv.Itoa(len(removed))}))
		},
	}
}

func (r *runner) reportProjectChange(result any, summary string) error {
	if err := r.printer.JSON(result); err != nil {
		return err
	}
	if summary != "" {
		r.printLine("%s", summary)
	}
	return nil
}

// --- the --project read views ------------------------------------------------

// projectViewForCWD returns the view of the project governing the working
// directory, which is what every read command with --project reports.
func (r *runner) projectViewForCWD(core *appcore.Core) (project.View, error) {
	cwd := r.cwd()
	if cwd == "" {
		return project.View{}, errors.New("cannot determine the working directory")
	}
	return core.Projects.ViewForCWD(cwd), nil
}

// noteProjectContext tells an interactive terminal that the directory it is
// standing in is governed by a .svc.toml, when the command it just ran
// answered globally (no --project). Without the note `svc current nodejs`
// printing 22.0.0 next to a `node -v` printing 20.11.0 reads as a bug rather
// than as the project pin doing its job.
func (r *runner) noteProjectContext(core *appcore.Core) {
	cwd := r.cwd()
	if cwd == "" {
		return
	}
	file := project.Discover(cwd, core.Home.Cfg.HomeDir())
	if file == "" {
		return
	}
	pins, err := project.Read(file)
	if err != nil || len(pins) == 0 {
		return
	}
	r.printer.Note("%s", r.printer.T("cli.projectContext", map[string]string{
		"file": file,
		"pins": project.FormatPins(pins),
	}))
}

// printProjectView renders a project view in the text modes: a header naming
// the project and its pin file, then one row per SDK with the project pin, the
// global version and the effective one. A pinned version that is not installed
// is painted as an error and explained on stderr with the command that fixes
// it.
func (r *runner) printProjectView(view project.View) {
	if view.HasFile {
		r.printer.Line("%s", r.printer.T("project.viewFile", map[string]string{
			"path": view.Path,
			"file": view.File,
		}))
	} else {
		r.printer.Line("%s", r.printer.T("project.viewNoFile", map[string]string{"path": view.Path}))
	}
	if view.Error != "" {
		r.printer.Line("%s", r.printer.Paint(view.Error, ToneError))
		return
	}
	table := Table{
		Columns: []Column{
			{Header: r.printer.T("path.sdkColumn", nil)},
			{Header: r.printer.T("project.columnProject", nil)},
			{Header: r.printer.T("project.columnGlobal", nil)},
			{Header: r.printer.T("project.columnEffective", nil)},
		},
	}
	for _, res := range view.SDKs {
		table.Rows = append(table.Rows, []string{
			res.DisplayName,
			orNone(res.ProjectVersion),
			orNone(res.GlobalVersion),
			orNone(res.EffectiveVersion),
		})
		if res.Missing {
			table.RowTones = append(table.RowTones, ToneError)
			continue
		}
		table.RowTones = append(table.RowTones, TonePlain)
	}
	r.printer.Table(table)
	for _, res := range view.SDKs {
		if res.Missing {
			r.printer.Note("%s", r.printer.T("project.missingPin", map[string]string{
				"sdk":     res.SDK,
				"name":    res.DisplayName,
				"version": res.ProjectVersion,
			}))
		}
	}
}

// resolutionFor finds one SDK's row in a project view.
func resolutionFor(view project.View, sdkID string) (project.Resolution, bool) {
	for _, res := range view.SDKs {
		if res.SDK == sdkID {
			return res, true
		}
	}
	return project.Resolution{}, false
}

// sameDir reports whether two paths name the same directory, folding case on
// Windows where the filesystem does.
func sameDir(a, b string) bool {
	clean := func(p string) string {
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return filepath.Clean(p)
	}
	a, b = clean(a), clean(b)
	if a == b {
		return true
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return false
}

// projectFlagHelp is the shared description of the --project flag every read
// command declares.
func (r *runner) addProjectFlag(cmd *cobra.Command, target *bool) {
	cmd.Flags().BoolVar(target, "project", false, r.T("cli.flag.project", nil))
}

// projectNoteIfGlobal prints the governing-project note for a read command
// that answered globally.
func (r *runner) projectNoteIfGlobal(core *appcore.Core, projectMode bool) {
	if !projectMode {
		r.noteProjectContext(core)
	}
}
