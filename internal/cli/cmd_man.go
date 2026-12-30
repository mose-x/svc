package cli

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/spf13/cobra"
)

// `svc man` writes the manual pages for the whole command tree.
//
// It is a read of the command tree and a write to a directory the user names --
// nothing under the SVC home is touched, which is why it takes no operation
// lock and never bootstraps the service graph. Generating pages is not a
// mutating SVC operation: two terminals running it write the same bytes, and
// the SVC store, shims.json and the shell rc are not involved.
//
// The pages come from the tree that is already built for this invocation, so
// they describe exactly the commands this binary ships, in the language this
// invocation speaks.
func (r *runner) newManCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "man [directory]",
		Short: r.T("cli.man.man.short", nil),
		Long:  r.T("cli.man.man.long", nil),
		Args:  r.rangeArgs(0, 1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			// The one argument is a directory, so the shell should offer
			// directories rather than files -- and nothing at all once it has
			// been given.
			if len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			return nil, cobra.ShellCompDirectiveFilterDirs
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			return r.runMan(cmd, args)
		},
	}
}

func (r *runner) runMan(cmd *cobra.Command, args []string) error {
	if r.home == nil {
		if err := r.resolveOptions(); err != nil {
			return err
		}
	}
	dir := ""
	if len(args) == 1 {
		dir = args[0]
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = defaultManDir(runtime.GOOS, home, os.Getenv("XDG_DATA_HOME"))
	}
	if dir == "" {
		// Windows has no man(1). Asking for a directory is a usage mistake the
		// caller can fix, not a failure of the operation, so it exits 2.
		return r.usageError(cmd, errors.New(r.T("cli.man.noDefaultDir", nil)))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	pages := r.renderManPages(manMeta{
		Version: r.home.AppInfo.Version,
		Date:    time.Now().Format("2006-01-02"),
	})
	names := make([]string, 0, len(pages))
	for _, page := range pages {
		if err := os.WriteFile(filepath.Join(dir, page.File), []byte(page.Body), 0o644); err != nil {
			return err
		}
		names = append(names, page.File)
	}

	result := ManResult{Directory: dir, Pages: names, Count: len(names)}
	if err := r.printer.JSON(result); err != nil {
		return err
	}
	r.printer.Line("%s", r.printer.T("cli.man.wrote", map[string]string{
		"count": strconv.Itoa(result.Count),
		"dir":   dir,
	}))
	// How to read them is advice, not a result: it goes to stderr so a pipe and
	// a --json consumer both stay clean.
	r.printer.Note("%s", r.printer.T("cli.man.manpathHint", map[string]string{
		"manpath": filepath.Dir(dir),
		"dir":     dir,
	}))
	return nil
}
