package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newListCmd() *cobra.Command {
	var kinds bool
	cmd := &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List repositories (or kinds with --kinds)",
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			t := &table{}
			if kinds {
				t.add(dim("KIND"), dim("PATH"), dim("TEMPLATE"), dim("REMOTE"), dim("DESCRIPTION"))
				for _, n := range ws.KindNames() {
					k := ws.Config.Kinds[n]
					tpl := k.Template
					if tpl == "" {
						tpl = dim("(empty)")
					}
					t.add(bold(n), k.Path+"/", tpl, ws.RemoteFor(n, "<name>"), k.Description)
				}
				t.print()
				return nil
			}
			repos, err := ws.Repos()
			if err != nil {
				return err
			}
			t.add(dim("KIND"), dim("PATH"), dim("BRANCH"), dim("URL"))
			for _, r := range repos {
				kind := r.Kind
				if kind == "" {
					kind = yellow("?")
				}
				t.add(kind, r.Path, r.Branch, dim(r.URL))
			}
			t.print()
			return nil
		},
	}
	cmd.Flags().BoolVarP(&kinds, "kinds", "k", false, "list the kinds of .wp.yaml")
	return cmd
}

func newForeachCmd() *cobra.Command {
	var (
		kind       string
		keepGoing  bool
		withParent bool
	)
	cmd := &cobra.Command{
		Use:   "foreach [flags] -- <command> [args...]",
		Short: "Run a command in every repository",
		Long: `Run a command in every checked-out submodule (and the workspace with
--workspace). WP_PATH, WP_KIND, WP_NAME and WP_WORKSPACE are exported.

  wp repo exec -- git log -1 --oneline
  wp repo exec -k chart -- helm lint .
  wp repo exec -- sh -c 'git branch --show-current'`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			repos, err := ws.Repos()
			if err != nil {
				return err
			}
			if withParent {
				repos = append([]workspace.Repo{{}}, repos...)
				repos[0].Path = "."
			}
			failed := 0
			for _, r := range repos {
				if kind != "" && r.Kind != kind {
					continue
				}
				dir := filepath.Join(ws.Root, filepath.FromSlash(r.Path))
				if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
					fmt.Printf("%s %s %s\n", yellow("»"), r.Path, dim("(not checked out)"))
					continue
				}
				fmt.Printf("%s %s\n", blue("»"), bold(r.Path))
				c := exec.Command(args[0], args[1:]...)
				c.Dir, c.Stdin, c.Stdout, c.Stderr = dir, os.Stdin, os.Stdout, os.Stderr
				c.Env = append(os.Environ(),
					"WP_PATH="+r.Path, "WP_KIND="+r.Kind, "WP_NAME="+filepath.Base(r.Path), "WP_WORKSPACE="+ws.Root)
				if err := c.Run(); err != nil {
					failed++
					fmt.Printf("%s %s: %v\n", red("✗"), r.Path, err)
					if !keepGoing {
						return &exitError{code: 1, msg: "command failed in " + r.Path}
					}
				}
			}
			if failed > 0 {
				return &exitError{code: 1, msg: fmt.Sprintf("command failed in %d repository(ies)", failed)}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&kind, "kind", "k", "", "only repositories of this kind")
	cmd.Flags().BoolVar(&keepGoing, "keep-going", false, "continue after a failure")
	cmd.Flags().BoolVar(&withParent, "workspace", false, "also run in the workspace itself (first)")
	return cmd
}

// remoteTemplates lists the go-getter sources used by the configuration:
// "kind <name>" or "init" -> source.
func remoteTemplates(ws *workspace.Workspace) [][2]string {
	var out [][2]string
	if u, err := workspace.LoadUser(); err == nil && scaffold.IsRemote(u.Init.Template) {
		out = append(out, [2]string{"init", u.Init.Template})
	}
	if ws != nil {
		for _, name := range ws.KindNames() {
			if t := ws.Config.Kinds[name].Template; scaffold.IsRemote(t) {
				out = append(out, [2]string{"kind " + name, t})
			}
		}
	}
	return out
}

const templatesHelp = `Templates are searched, first match wins, in:
  1. template_dirs (of .wp.yaml, then of the user config)
  2. <workspace>/.wp/templates/<name>/
  3. ~/.config/wp/templates/<name>/  ($WP_TEMPLATES)

A template can also be a remote source, fetched with HashiCorp go-getter
(Terraform module syntax) into ~/.cache/wp/templates ($WP_CACHE):

  git@gitlab.example.com:group/templates.git//chart?ref=v1.2.0
  git::https://gitlab.example.com/group/chart.git?ref=main
  github.com/org/templates//terraform

"//dir" picks a sub-directory, "?ref=" a tag, branch or commit. Use it as
the template of a kind, as init.template or with -t. Downloads are cached
and only refreshed by "wp template update". Local directories are written
./dir, ../dir, /dir or ~/dir.

wp ships no template (see examples/templates in its repository). A template
is a directory with an optional template.yaml (description, delims,
questions, repeat) and files; only *.tmpl files are rendered
(text/template), paths are always rendered.`

func newTemplateCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "template",
		Aliases: []string{"t"},
		Short:   "List, show and update templates",
		Long:    templatesHelp,
	}
	cmd.AddCommand(newTemplateListCmd(), newTemplateShowCmd(), newTemplateUpdateCmd())
	return cmd
}

func newTemplateListCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "list",
		Aliases: []string{"ls"},
		Short:   "List the templates and the remote ones of the configuration",
		Long:    templatesHelp,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, _ := loadWorkspace() // templates work outside a workspace too
			reg := registry(ws)
			entries, err := reg.List()
			if err != nil {
				return err
			}
			remotes := remoteTemplates(ws)
			if len(entries) == 0 && len(remotes) == 0 {
				fmt.Println("no template: add template_dirs to ~/.config/wp/config.yaml or templates to " + scaffold.UserDir())
				return nil
			}
			if len(entries) > 0 {
				t := &table{}
				t.add("TEMPLATE", "ORIGIN", "DESCRIPTION")
				for _, e := range entries {
					origin := e.Origin
					if len(e.Shadows) > 0 {
						origin += dim(" (overrides " + strings.Join(e.Shadows, ", ") + ")")
					}
					t.add(bold(e.Name), origin, e.Description)
				}
				t.print()
			}
			if len(remotes) > 0 {
				rt := &table{}
				rt.add("USED BY", "REMOTE TEMPLATE", "CACHE")
				for _, r := range remotes {
					state := yellow("not fetched")
					if (scaffold.RemoteSpec{Src: r[1]}).Cached() {
						state = green("cached")
					}
					rt.add(r[0], r[1], state)
				}
				rt.print()
			}
			return nil
		},
	}
}

func newTemplateShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show <name|source>",
		Short: "Show the description and the questions of a template",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, _ := loadWorkspace()
			tpl, err := registry(ws).Find(args[0])
			if err != nil {
				return err
			}
			fmt.Printf("%s  %s\n%s\n", bold(tpl.Name), dim(tpl.Origin), tpl.Manifest.Description)
			if d := tpl.Manifest.Delims; len(d) == 2 {
				fmt.Printf("delimiters: %s %s\n", d[0], d[1])
			}
			if len(tpl.Manifest.Questions) == 0 {
				return nil
			}
			t := &table{}
			t.add("QUESTION", "TYPE", "DEFAULT", "PROMPT")
			for _, q := range tpl.Manifest.Questions {
				typ := q.Type
				if typ == "" {
					typ = "string"
				}
				if typ == "choice" {
					typ += "(" + strings.Join(q.Choices, "|") + ")"
				}
				t.add(q.Name, typ, q.Default, q.Prompt)
			}
			t.print()
			fmt.Printf("%s\n", dim("answer without prompt: --set name=value; always available: .Name .Project .Kind .Path .Remote .Branch"))
			return nil
		},
	}
}

func newTemplateUpdateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update [source]",
		Short: "Download the remote templates again (all of the configuration, or one)",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, _ := loadWorkspace()
			reg := registry(ws)
			reg.Update = true
			remotes := remoteTemplates(ws)
			if len(args) == 1 {
				remotes = [][2]string{{"argument", args[0]}}
			}
			if len(remotes) == 0 {
				fmt.Println("no remote template in the configuration")
				return nil
			}
			failed := 0
			for _, r := range remotes {
				if err := ui.Spin("downloading "+r[1], func() error {
					_, err := reg.Find(r[1])
					return err
				}); err != nil {
					fmt.Printf("  %s %s: %v\n", badge("error"), r[0], err)
					failed++
					continue
				}
				fmt.Printf("  %s %s %s\n", badge("updated"), r[0], dim(r[1]))
			}
			if failed > 0 {
				return &exitError{code: 1, msg: fmt.Sprintf("%d template(s) not updated", failed)}
			}
			return nil
		},
	}
}

func newAgentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "agent",
		Short: "Refresh the generated repository table of the agent file",
		Long: `Rewrite the block between the wp:repos markers of the agent_file of the
configuration (e.g. AGENT.md) with the current submodules. wp repo add, adopt,
mv and sync do it automatically when agent_file is set.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			if ws.Config.AgentFile == "" {
				return fmt.Errorf("no agent_file in the configuration (e.g. agent_file: AGENT.md)")
			}
			ok, err := ws.UpdateAgent()
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%s is missing or has no wp:repos block; add these lines where the table should go:\n<!-- wp:repos:begin (generated by `wp project refresh`, do not edit) -->\n<!-- wp:repos:end -->", ws.Config.AgentFile)
			}
			fmt.Printf("%s updated\n", ws.Config.AgentFile)
			return nil
		},
	}
}

func newPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path [name | kind/name]",
		Short: "Print the absolute path of the workspace or of a repository",
		Long: `Print a path, handy in shell functions:

  :w() { cd "$(wp repo path "$@")"; }    # :w   -> workspace, :w gateway -> its repo`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			if len(args) == 0 {
				fmt.Println(ws.Root)
				return nil
			}
			repos, err := ws.Repos()
			if err != nil {
				return err
			}
			var matches []string
			for _, r := range repos {
				if r.Path == args[0] || filepath.Base(r.Path) == args[0] || r.Kind+"/"+filepath.Base(r.Path) == args[0] {
					matches = append(matches, r.Path)
				}
			}
			switch len(matches) {
			case 0:
				return fmt.Errorf("no repository named %q", args[0])
			case 1:
				fmt.Println(filepath.Join(ws.Root, filepath.FromSlash(matches[0])))
				return nil
			}
			return fmt.Errorf("%q is ambiguous: %s (use kind/name)", args[0], strings.Join(matches, ", "))
		},
	}
}
