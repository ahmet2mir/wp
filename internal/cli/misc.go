package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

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

  wp foreach -- git log -1 --oneline
  wp foreach -k chart -- helm lint .
  wp foreach -- sh -c 'git branch --show-current'`,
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

func newTemplatesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "templates [name]",
		Aliases: []string{"tpl"},
		Short:   "List templates, or show the questions of one",
		Long: `Templates are searched, first match wins, in:
  1. template_dirs of .wp.yaml
  2. <workspace>/.wp/templates/<name>/
  3. ~/.config/wp/templates/<name>/  ($WP_TEMPLATES)
  4. built-in templates

A template is a directory with an optional template.yaml (description,
delims, questions) and files; only *.tmpl files are rendered (text/template),
paths are always rendered. "_workspace" is the skeleton of wp init.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, _ := loadWorkspace() // templates work outside a workspace too
			reg := registry(ws)
			if len(args) == 1 {
				tpl, err := reg.Find(args[0])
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
				fmt.Println()
				t := &table{}
				t.add(dim("QUESTION"), dim("TYPE"), dim("DEFAULT"), dim("PROMPT"))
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
				fmt.Printf("\n%s\n", dim("answer without prompt: --set name=value; always available: .Name .Project .Kind .Path .Remote .Branch"))
				return nil
			}
			entries, err := reg.List()
			if err != nil {
				return err
			}
			t := &table{}
			t.add(dim("TEMPLATE"), dim("ORIGIN"), dim("DESCRIPTION"))
			for _, e := range entries {
				origin := e.Origin
				if len(e.Shadows) > 0 {
					origin += dim(" (overrides " + strings.Join(e.Shadows, ", ") + ")")
				}
				t.add(bold(e.Name), origin, e.Description)
			}
			t.print()
			return nil
		},
	}
	return cmd
}

func newAgentCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "agent",
		Short: "Refresh the generated repository table of AGENT.md",
		Long: `Rewrite the block between the wp:repos markers of AGENT.md with the
current submodules. wp add, wp adopt and wp sync do it automatically.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			ok, err := ws.UpdateAgent()
			if err != nil {
				return err
			}
			if !ok {
				return fmt.Errorf("%s has no wp:repos block; add these lines where the table should go:\n<!-- wp:repos:begin (generated by `wp agent`, do not edit) -->\n<!-- wp:repos:end -->", workspace.AgentFile)
			}
			fmt.Printf("%s updated\n", workspace.AgentFile)
			return nil
		},
	}
}

func newPathCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "path [name | kind/name]",
		Short: "Print the absolute path of the workspace or of a repository",
		Long: `Print a path, handy in shell functions:

  :w() { cd "$(wp path "$@")"; }    # :w   -> workspace, :w gateway -> its repo`,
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
