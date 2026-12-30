package cli

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/deps"
	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newDepsCmd() *cobra.Command {
	var (
		kind      string
		ecos      []string
		check     bool
		patch     bool
		test      bool
		force     bool
		verbose   bool
		indirect  bool
		noMessage bool
	)
	cmd := &cobra.Command{
		Use:   "deps [repo...]",
		Short: "Update the dependencies of every repository (Go today)",
		Long: `Find the projects of each repository by technology and update their
dependencies. Supported: go (go get -u -t ./... && go mod tidy, then
go mod vendor when vendored). Every go.mod of a repository is handled, each
module on its own (GOWORK=off).

  wp repo deps                   # every repository
  wp repo deps gateway tool      # some repositories (name, path or kind/name)
  wp repo deps -k code --check   # only list available updates
  wp repo deps --patch --test    # patch releases only, then go build && go test

Nothing is committed: for each updated repository the commit message is
written to .commits/<repository>.txt, or appended to the message already
pending there (--no-message to skip); review it, then wp c.

A module whose go.mod or go.sum has uncommitted changes is skipped unless
--force. Major versions are never upgraded.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			ecosystems, err := deps.Find(ecos)
			if err != nil {
				return err
			}
			repos, err := selectRepos(ws, args, kind)
			if err != nil {
				return err
			}
			ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
			defer stop()
			opts := deps.Options{Patch: patch, Test: test}
			if verbose {
				opts.Log = os.Stderr
			}

			var updated, failed, skipped, found int
			var messages []string
			var checkRows [][]string
			for _, r := range repos {
				repoDir := filepath.Join(ws.Root, filepath.FromSlash(r.Path))
				if !git.IsRepo(repoDir) {
					continue
				}
				var mods []moduleChanges
				for _, eco := range ecosystems {
					for _, mod := range eco.Manifests(repoDir) {
						found++
						dir := filepath.Join(repoDir, filepath.FromSlash(mod))
						label := fmt.Sprintf("%s %s", dim(eco.Name()), bold(path.Join(r.Path, mod)))
						if check {
							var outdated []deps.Dependency
							err := ui.Spin("checking "+path.Join(r.Path, mod), func() error {
								var err error
								outdated, err = eco.Outdated(ctx, dir)
								return err
							})
							project := path.Join(r.Path, mod)
							switch {
							case err != nil:
								checkRows = append(checkRows, []string{red("✗"), project, eco.Name(), red(firstLine(err)), "", ""})
								failed++
							case len(outdated) == 0:
								checkRows = append(checkRows, []string{green("✓"), project, eco.Name(), dim("up to date"), "", ""})
							default:
								for i, d := range outdated {
									icon, name := yellow("!"), project
									if i > 0 {
										icon, name = "", ""
									}
									checkRows = append(checkRows, []string{icon, name, eco.Name(), d.Path, d.From, green(d.To)})
								}
								updated++
							}
							continue
						}
						if dirty := dirtyFiles(repoDir, mod, eco.Files()); len(dirty) > 0 && !force {
							fmt.Printf("%s %s %s\n", yellow("-"), label, yellow("skip: uncommitted "+strings.Join(dirty, ", ")+" (--force)"))
							skipped++
							continue
						}
						fmt.Printf("%s %s\n", blue("»"), label)
						var changes []deps.Dependency
						update := func() error {
							var err error
							changes, err = eco.Update(ctx, dir, opts)
							return err
						}
						var err error
						if verbose {
							err = update() // the commands print their output
						} else {
							err = ui.Spin("updating "+path.Join(r.Path, mod), update)
						}
						if err != nil {
							fmt.Printf("  %s %s\n", badge("error"), firstLine(err))
							failed++
							continue
						}
						printChanges(changes, indirect)
						if len(changes) > 0 {
							updated++
							mods = append(mods, moduleChanges{Eco: eco.Title(), Module: mod, Changes: changes})
						}
					}
				}
				if len(mods) > 0 && !noMessage {
					file := ws.CommitFile(r.Path)
					state, err := writeDepsMessage(file, mods, patch, test)
					if err != nil {
						return err
					}
					fmt.Printf("  %s %s (%s)\n", badge("message"), relPath(ws, file), state)
					messages = append(messages, relPath(ws, file))
				}
			}
			if len(checkRows) > 0 {
				ui.PrintTable([]string{"", "PROJECT", "ECO", "DEPENDENCY", "CURRENT", "LATEST"}, checkRows)
			}
			switch {
			case found == 0:
				fmt.Println("no project found (supported: go)")
			case check:
				fmt.Printf("\n%d project(s), %d with updates\n", found, updated)
			default:
				fmt.Printf("\n%d project(s): %s, %d skipped, %s\n", found,
					green(fmt.Sprintf("%d updated", updated)), skipped, red(fmt.Sprintf("%d failed", failed)))
				if len(messages) > 0 {
					fmt.Println(dim("review the diffs and " + strings.Join(messages, ", ") + ", then: wp c"))
				} else if updated > 0 {
					fmt.Println(dim("review: wp repo exec -- git diff --stat"))
				}
			}
			if failed > 0 {
				return &exitError{code: 1, msg: fmt.Sprintf("%d project(s) failed", failed)}
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&kind, "kind", "k", "", "only repositories of this kind")
	cmd.Flags().StringSliceVarP(&ecos, "eco", "e", nil, "only these ecosystems (go)")
	cmd.Flags().BoolVarP(&check, "check", "c", false, "list available updates, change nothing")
	cmd.Flags().BoolVar(&patch, "patch", false, "patch releases only")
	cmd.Flags().BoolVar(&test, "test", false, "build and test after updating")
	cmd.Flags().BoolVar(&force, "force", false, "update even when manifests have uncommitted changes")
	cmd.Flags().BoolVarP(&verbose, "verbose", "v", false, "show the commands and their output")
	cmd.Flags().BoolVar(&indirect, "indirect", false, "also list the indirect dependency changes")
	cmd.Flags().BoolVar(&noMessage, "no-message", false, "do not write the commit message in .commits/")
	return cmd
}

// selectRepos filters the submodules by name/path/kind/name and kind.
func selectRepos(ws *workspace.Workspace, names []string, kind string) ([]workspace.Repo, error) {
	repos, err := ws.Repos()
	if err != nil {
		return nil, err
	}
	var out []workspace.Repo
	matched := map[string]bool{}
	for _, r := range repos {
		if kind != "" && r.Kind != kind {
			continue
		}
		if len(names) == 0 {
			out = append(out, r)
			continue
		}
		for _, n := range names {
			if matchRepo(r, n) {
				out = append(out, r)
				matched[n] = true
				break
			}
		}
	}
	for _, n := range names {
		if !matched[n] {
			return nil, fmt.Errorf("no repository matches %q", n)
		}
	}
	return out, nil
}

func matchRepo(r workspace.Repo, n string) bool {
	n = strings.TrimSuffix(n, "/")
	return r.Path == n || path.Base(r.Path) == n || r.Kind+"/"+path.Base(r.Path) == n
}

// dirtyFiles returns the manifest files of mod with uncommitted changes.
func dirtyFiles(repo, mod string, files []string) []string {
	var paths []string
	for _, f := range files {
		paths = append(paths, path.Join(mod, f))
	}
	out, err := git.Run(repo, append([]string{"status", "--porcelain", "--"}, paths...)...)
	if err != nil || out == "" {
		return nil
	}
	var dirty []string
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			dirty = append(dirty, f[len(f)-1])
		}
	}
	return dirty
}

func printChanges(changes []deps.Dependency, indirect bool) {
	if len(changes) == 0 {
		fmt.Printf("  %s\n", dim("already up to date"))
		return
	}
	hidden := 0
	for _, c := range changes {
		if c.Indirect && !indirect {
			hidden++
			continue
		}
		fmt.Printf("  %s %s\n", green("↑"), c)
	}
	if hidden > 0 {
		fmt.Printf("  %s\n", dim(fmt.Sprintf("+ %d indirect (--indirect)", hidden)))
	}
}

func firstLine(err error) string {
	line, _, _ := strings.Cut(err.Error(), "\n")
	return line
}
