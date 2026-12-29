// Package cli implements the wp command line.
package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// Version is set at build time with -ldflags "-X ...cli.Version=..."
// (Makefile, GoReleaser); `go install ...@v1.2.3` builds get the module
// version instead, see version().
var Version = "dev"

func version() string {
	if Version != "dev" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return strings.TrimPrefix(bi.Main.Version, "v")
	}
	return Version
}

type globals struct {
	dir     string
	noColor bool
}

var g globals

// Execute runs the root command.
func Execute() {
	if err := newRoot().Execute(); err != nil {
		fmt.Fprintln(os.Stderr, red("error:"), err)
		os.Exit(exitCode(err))
	}
}

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "wp",
		Short: "Manage project workspaces made of git submodules",
		Long: `wp manages project workspaces: <root>/<project>/workspace/, the git
superproject agents start in.

Every repository is a git submodule of workspace/. wp imposes no layout:
kinds (a directory of repositories and its template), the directories
created next to workspace/ and the templates all come from
~/.config/wp/config.yaml, overridden by each workspace .wp.yaml.

"wp o <project>" goes to a project workspace (a real cd once
eval "$(wp shell)" is in your shell rc), "wp oa <project>" runs the
agent (claude) there.`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version(),
		PersistentPreRun: func(*cobra.Command, []string) {
			if g.noColor {
				colorEnabled = false
			}
		},
	}
	showAliases(root)
	root.PersistentFlags().StringVarP(&g.dir, "dir", "C", ".", "run as if wp was started in this directory")
	root.PersistentFlags().BoolVar(&g.noColor, "no-color", false, "disable colors (also NO_COLOR)")
	root.AddCommand(
		newInitCmd(),
		newAddCmd(),
		newAdoptCmd(),
		newMvCmd(),
		newDelCmd(),
		newRenameCmd(),
		newGetCmd(),
		newCheckCmd(),
		newSyncCmd(),
		newListCmd(),
		newForeachCmd(),
		newTemplatesCmd(),
		newAgentCmd(),
		newPathCmd(),
		newOpenCmd(),
		newOpenAgentCmd(),
		newShellCmd(),
		newProjectsCmd(),
		newDepsCmd(),
		newCommitCmd(),
		newConfigCmd(),
	)
	return root
}

// showAliases lists the short names next to each command in help output:
// "open, o      Open a project...".
func showAliases(root *cobra.Command) {
	cobra.AddTemplateFunc("cmdNames", func(c *cobra.Command) string {
		return strings.Join(append([]string{c.Name()}, c.Aliases...), ", ")
	})
	cobra.AddTemplateFunc("cmdNamesPadding", func(c *cobra.Command) int {
		width := 0
		if c.HasParent() {
			for _, sub := range c.Parent().Commands() {
				if !sub.IsAvailableCommand() && sub.Name() != "help" {
					continue
				}
				if l := len(strings.Join(append([]string{sub.Name()}, sub.Aliases...), ", ")); l > width {
					width = l
				}
			}
		}
		return width + 1
	})
	root.SetUsageTemplate(strings.ReplaceAll(root.UsageTemplate(),
		"{{rpad .Name .NamePadding }}", "{{rpad (cmdNames .) (cmdNamesPadding .) }}"))
}

func loadWorkspace() (*workspace.Workspace, error) {
	return workspace.Load(g.dir)
}

// registry returns the template search path of a workspace (ws may be nil):
// template_dirs (.wp.yaml ones first, then the user config ones),
// <workspace>/.wp/templates, then the user directory. wp ships no template.
func registry(ws *workspace.Workspace) *scaffold.Registry {
	r := &scaffold.Registry{}
	dirs := []string(nil)
	if ws != nil {
		dirs = ws.Config.TemplateDirs
	} else if u, err := workspace.LoadUser(); err == nil {
		dirs = u.TemplateDirs
	}
	for _, d := range dirs {
		if s, ok := scaffold.DirSource(d, d); ok {
			r.Sources = append(r.Sources, s)
		}
	}
	if ws != nil {
		if s, ok := scaffold.DirSource("workspace", filepath.Join(ws.Root, ".wp", "templates")); ok {
			r.Sources = append(r.Sources, s)
		}
	}
	if dir := scaffold.UserDir(); dir != "" {
		if s, ok := scaffold.DirSource("user", dir); ok {
			r.Sources = append(r.Sources, s)
		}
	}
	return r
}

// parseSets turns ["k=v", ...] into a map.
func parseSets(sets []string) (map[string]any, error) {
	values := map[string]any{}
	for _, s := range sets {
		k, v, ok := strings.Cut(s, "=")
		if !ok || k == "" {
			return nil, fmt.Errorf("--set %q: expected key=value", s)
		}
		values[k] = v
	}
	return values, nil
}

// asker returns the interactive prompter, or nil to keep defaults.
func asker(yes bool) scaffold.Asker {
	if yes || !scaffold.IsTerminal(os.Stdin) {
		return nil
	}
	return scaffold.NewPrompter(os.Stdin, os.Stderr)
}

// exitError carries a specific exit code.
type exitError struct {
	code int
	msg  string
}

func (e *exitError) Error() string { return e.msg }

func exitCode(err error) int {
	if e, ok := err.(*exitError); ok {
		return e.code
	}
	return 1
}

func validName(name string) error {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\ `) || strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid name %q", name)
	}
	return nil
}
