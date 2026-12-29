package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/scaffold"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newDelCmd() *cobra.Command {
	var (
		yes    bool
		force  bool
		keep   bool
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:     "del <repo>",
		Aliases: []string{"rm"},
		Short:   "Remove a repository from the workspace",
		Long: `Remove a submodule: git submodule deinit, git rm (gitlink and .gitmodules
entry, staged), its git directory in .git/modules, the directories left
empty (a kind directory is kept) and its pending commit message.

Refused when work would be lost: uncommitted or untracked changes, commits
on no remote (any local branch) or a stash; --force deletes anyway. The
remote repository is never touched.

  wp del deploy/charts/old          # asks for confirmation
  wp del old -y                     # no question (required without a terminal)
  wp del old --keep                 # unregister only, keep the files (an orphan)
  wp del old -n                     # show what would be done

Nothing is committed: describe it in the workspace message, then wp commit.`,
		Args: cobra.ExactArgs(1),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			ws, err := loadWorkspace()
			if err != nil || len(args) > 0 {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			repos, _ := ws.Repos()
			var paths []string
			for _, r := range repos {
				paths = append(paths, r.Path)
			}
			return paths, cobra.ShellCompDirectiveNoFileComp
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			rel, err := findRepo(ws, args[0])
			if err != nil {
				return err
			}
			repo, err := repoAt(ws, rel)
			if err != nil {
				return err
			}
			dir := filepath.Join(ws.Root, filepath.FromSlash(rel))

			if risks := lossRisks(dir); len(risks) > 0 && !force && !keep {
				return fmt.Errorf("%s: %s would be lost (--keep keeps the files, --force deletes anyway)", rel, strings.Join(risks, ", "))
			}
			action := "delete"
			if keep {
				action = "unregister (files kept)"
			}
			fmt.Printf("%s %s %s\n", red(action), bold(rel), dim(repo.URL))
			if dryRun {
				return nil
			}
			if !yes {
				if !scaffold.IsTerminal(os.Stdin) {
					return fmt.Errorf("confirmation needed: run it in a terminal or pass -y")
				}
				fmt.Fprintf(os.Stderr, "%s %s? [y/N] ", action, rel)
				answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "yes" && a != "o" && a != "oui" {
					fmt.Println("cancelled")
					return nil
				}
			}
			if out, _ := git.Run(ws.Root, "diff", "--name-only", "--", ".gitmodules"); out != "" {
				return fmt.Errorf(".gitmodules has unstaged changes: stage them (git add .gitmodules) or commit first")
			}

			if keep {
				// git rm --cached keeps the .gitmodules entry: drop it too.
				if _, err := git.Run(ws.Root, "rm", "--quiet", "--cached", "--", rel); err != nil {
					return err
				}
				if _, err := git.Run(ws.Root, "config", "--file", ".gitmodules", "--remove-section", "submodule."+repo.Name); err != nil {
					return err
				}
				if _, err := git.Run(ws.Root, "add", "--", ".gitmodules"); err != nil {
					return err
				}
				_, _ = git.Run(ws.Root, "config", "--remove-section", "submodule."+repo.Name)
				fmt.Printf("  %s %s is now an orphan repository (wp adopt %s registers it again)\n", dim("note"), rel, rel)
			} else if err := deleteSubmodule(ws, repo, dir); err != nil {
				return err
			}

			if msg := ws.CommitFile(rel); fileExists(msg) {
				if err := os.Remove(msg); err != nil {
					return err
				}
				fmt.Printf("  %s pending message %s removed\n", yellow("warn"), relPath(ws, msg))
			}
			if ok, err := ws.UpdateAgent(); err != nil {
				return err
			} else if ok {
				fmt.Printf("  %s %s repository table\n", green("update"), ws.Config.AgentFile)
			}
			fmt.Printf("  %s staged in the workspace: describe it in %s, then wp commit\n",
				dim("next"), relPath(ws, ws.CommitFile(".")))
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "delete even when uncommitted or unpushed work would be lost")
	cmd.Flags().BoolVar(&keep, "keep", false, "only unregister the submodule, keep its files")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show what would be done")
	return cmd
}

func repoAt(ws *workspace.Workspace, rel string) (workspace.Repo, error) {
	repos, err := ws.Repos()
	if err != nil {
		return workspace.Repo{}, err
	}
	for _, r := range repos {
		if r.Path == rel {
			return r, nil
		}
	}
	return workspace.Repo{}, fmt.Errorf("%s is not a submodule", rel)
}

// lossRisks lists what deleting the checked-out repository at dir would
// lose; nothing when it is not checked out.
func lossRisks(dir string) []string {
	if !git.IsRepo(dir) {
		return nil
	}
	var risks []string
	if st, err := git.GetStatus(dir); err == nil {
		if st.Changed > 0 {
			risks = append(risks, fmt.Sprintf("%d uncommitted change(s)", st.Changed))
		}
		if st.Untracked > 0 {
			risks = append(risks, fmt.Sprintf("%d untracked file(s)", st.Untracked))
		}
	}
	if git.HasCommit(dir) {
		// Commits of any local branch that no remote-tracking branch holds.
		// A detached HEAD may hold commits of no branch: count them too.
		count := func(args ...string) int {
			out, err := git.Run(dir, append([]string{"rev-list", "--count"}, args...)...)
			n, _ := strconv.Atoi(out)
			if err != nil {
				return 0
			}
			return n
		}
		if n := count("--branches", "--not", "--remotes"); n > 0 {
			risks = append(risks, fmt.Sprintf("%d commit(s) on no remote", n))
		} else if n := count("HEAD", "--not", "--remotes"); n > 0 {
			risks = append(risks, fmt.Sprintf("%d commit(s) of HEAD on no remote", n))
		}
	}
	if git.HasStash(dir) {
		risks = append(risks, "a stash")
	}
	return risks
}

// deleteSubmodule removes the submodule, its files and its git directory.
func deleteSubmodule(ws *workspace.Workspace, repo workspace.Repo, dir string) error {
	if git.IsRepo(dir) {
		// A .git directory inside the work tree blocks deinit: move it to
		// .git/modules first, it is deleted below.
		if _, err := git.Run(ws.Root, "submodule", "absorbgitdirs", "--", repo.Path); err != nil {
			return err
		}
	}
	if _, err := git.Run(ws.Root, "submodule", "deinit", "--force", "--quiet", "--", repo.Path); err != nil {
		return err
	}
	if _, err := git.Run(ws.Root, "rm", "--quiet", "--force", "--", repo.Path); err != nil {
		return err
	}
	if gitDir, err := git.Run(ws.Root, "rev-parse", "--absolute-git-dir"); err == nil {
		modules := filepath.Join(gitDir, "modules", filepath.FromSlash(repo.Name))
		if err := os.RemoveAll(modules); err != nil {
			return err
		}
	}
	_ = os.RemoveAll(dir) // git rm leaves it when it held untracked files
	pruneEmptyParents(ws, repo.Path)
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
