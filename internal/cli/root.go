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
	"github.com/ahmet2mir/wp/internal/ui"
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
	dir      string
	project  string   // the first --project
	projects []string // every --project (several: wp oa only)
	root     string
	noColor  bool
}

// multiProject marks the commands accepting several --project.
const multiProject = "wp/multi-project"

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
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error {
			if g.noColor {
				ui.DisableColor()
			}
			if len(g.projects) > 0 {
				g.project = g.projects[0]
			}
			if len(g.projects) > 1 && cmd.Annotations[multiProject] == "" {
				return fmt.Errorf("several --project: only wp oa accepts them")
			}
			return nil
		},
	}
	showAliases(root)
	root.PersistentFlags().StringVarP(&g.dir, "dir", "C", ".", "run as if wp was started in this directory")
	root.PersistentFlags().StringArrayVarP(&g.projects, "project", "p", nil, "act on the workspace of this project instead of the current one (repeatable for containers)")
	root.PersistentFlags().StringVar(&g.root, "root", "", "directory holding the projects (default: $WP_ROOT, root of the config, ~/workspaces/projects)")
	_ = root.MarkPersistentFlagDirname("root")
	root.PersistentFlags().BoolVar(&g.noColor, "no-color", false, "disable colors (also NO_COLOR)")
	root.AddGroup(
		&cobra.Group{ID: "main", Title: "Commands:"},
		&cobra.Group{ID: "short", Title: "Shortcuts:"},
	)
	for _, c := range []*cobra.Command{newProjectCmd(), newRepoCmd(), newTemplateCmd(), newConfigCmd(), newShellCmd()} {
		c.GroupID = "main"
		root.AddCommand(c)
	}
	for _, c := range []*cobra.Command{
		shortcut(newOpenCmd(), "o [project]", "wp project open: go to a project"),
		shortcut(newOpenAgentCmd(), "oa [project] [-- agent args...]", "wp project agent: run the agent in a project"),
		shortcut(newStatusCmd(), "st", "wp project status"),
		shortcut(newSyncCmd(), "sync", "wp project sync"),
		shortcut(newCommitCmd(), "c [repo...]", "wp project commit"),
	} {
		c.GroupID = "short"
		root.AddCommand(c)
	}
	root.SetHelpCommandGroupID("main")
	root.SetCompletionCommandGroupID("main")
	root.RegisterFlagCompletionFunc("project", func(*cobra.Command, []string, string) ([]string, cobra.ShellCompDirective) {
		return projectNames(), cobra.ShellCompDirectiveNoFileComp
	})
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

// loadWorkspace loads the workspace of --project, or the one containing
// the current directory (-C).
func loadWorkspace() (*workspace.Workspace, error) {
	if g.project != "" {
		if err := validName(g.project); err != nil {
			return nil, err
		}
		dir, err := workspace.FindProject(defaultRoot(), g.project)
		if err != nil {
			return nil, err
		}
		return workspace.LoadAt(dir)
	}
	return workspace.Load(g.dir)
}

// shortcut renames a command for its top-level shortcut.
func shortcut(cmd *cobra.Command, use, short string) *cobra.Command {
	cmd.Use, cmd.Short, cmd.Aliases = use, short, nil
	return cmd
}

// as renames a command inside a group.
func as(cmd *cobra.Command, use string, aliases ...string) *cobra.Command {
	cmd.Use, cmd.Aliases = use, aliases
	return cmd
}

func newProjectCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "project",
		Aliases: []string{"p"},
		Short:   "Create, clone, open, check, sync and delete projects",
	}
	cmd.AddCommand(
		as(newInitCmd(), "new [project | path]", "init"),
		newGetCmd(),
		as(newProjectsCmd(), "list", "ls"),
		as(newOpenCmd(), "open [project]", "o"),
		as(newOpenAgentCmd(), "agent [project] [-- agent args...]", "oa"),
		newStatusCmd(),
		newCheckCmd(),
		newSyncCmd(),
		as(newCommitCmd(), "commit [repo...]", "c"),
		newProjectDelCmd(),
		as(newAgentCmd(), "refresh"),
	)
	return cmd
}

func newRepoCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "repo",
		Aliases: []string{"r"},
		Short:   "Add, adopt, move, rename, delete and update the repositories of a project",
	}
	cmd.AddCommand(
		newAddCmd(),
		newAdoptCmd(),
		as(newDelCmd(), "del <repo>", "rm"),
		newMvCmd(),
		newRenameCmd(),
		as(newListCmd(), "list", "ls"),
		newPathCmd(),
		newDepsCmd(),
		as(newForeachCmd(), "exec [flags] -- <command> [args...]", "foreach"),
	)
	return cmd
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
	add := func(origin, dir string) {
		r.Searched = append(r.Searched, dir)
		if s, ok := scaffold.DirSource(origin, dir); ok {
			r.Sources = append(r.Sources, s)
		}
	}
	for _, d := range dirs {
		add(d, d)
	}
	if ws != nil {
		add("workspace", filepath.Join(ws.Root, ".wp", "templates"))
	}
	if dir := scaffold.UserDir(); dir != "" {
		add("user", dir)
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

// formAsker asks template questions with huh forms.
type formAsker struct{}

func (formAsker) Ask(q scaffold.Question, def string) (string, error) {
	return ui.Ask(ui.Question{Name: q.Name, Prompt: q.Prompt, Help: q.Help, Type: q.Type, Choices: q.Choices, Required: q.Required}, def)
}

// asker returns the interactive form asker, or nil to keep defaults.
func asker(yes bool) scaffold.Asker {
	if yes || !ui.CanPrompt() {
		return nil
	}
	return formAsker{}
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
