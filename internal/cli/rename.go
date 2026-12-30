package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newRenameCmd() *cobra.Command {
	var (
		url    string
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:   "rename <repo> <new-name>",
		Short: "Rename a repository (directory, submodule name, optionally its URL)",
		Long: `Rename a submodule in its directory: code/old -> code/new. The directory is
moved with git mv and the submodule name follows (.gitmodules section,
.git/modules directory), as if it had been added under the new name. Its
pending commit message is renamed too.

  wp repo rename code/old new
  wp repo rename old new --url git@gitlab.example.com:group/new.git   # renamed upstream too

--url updates .gitmodules and the origin of the submodule; the remote
repository itself is never touched. To change the kind, use wp repo mv.
Nothing is committed: describe it in the workspace message, then wp c.`,
		Args: cobra.ExactArgs(2),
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
			src, err := findRepo(ws, args[0])
			if err != nil {
				return err
			}
			name := args[1]
			if err := validName(name); err != nil {
				return fmt.Errorf("%w (a name, not a path: use wp repo mv to change the kind)", err)
			}
			if url != "" && strings.ContainsAny(url, " \t\n") {
				return fmt.Errorf("invalid URL %q", url)
			}
			dst := path.Join(path.Dir(src), name)
			if dst == src && url == "" {
				fmt.Printf("%s is already named %s\n", src, name)
				return nil
			}
			if dst != src {
				if _, err := os.Lstat(filepath.Join(ws.Root, filepath.FromSlash(dst))); err == nil {
					return fmt.Errorf("%s already exists", dst)
				}
			}
			fmt.Printf("%s %s -> %s", badge("rename"), src, bold(dst))
			if url != "" {
				fmt.Printf(" %s", dim(url))
			}
			fmt.Println()
			if dryRun {
				return nil
			}
			if out, _ := git.Run(ws.Root, "diff", "--name-only", "--", ".gitmodules"); out != "" {
				return fmt.Errorf(".gitmodules has unstaged changes: stage them (git add .gitmodules) or commit first")
			}
			repo, err := repoAt(ws, src)
			if err != nil {
				return err
			}
			if dst != src {
				if err := moveRepo(ws, src, dst); err != nil {
					return err
				}
				if err := alignSubmoduleName(ws, repo.Name, dst); err != nil {
					return err
				}
				pruneEmptyParents(ws, src)
				moveCommitMessage(ws, src, dst)
			}
			if url != "" {
				current, err := repoAt(ws, dst)
				if err != nil {
					return err
				}
				steps := [][]string{
					{"config", "--file", ".gitmodules", "submodule." + current.Name + ".url", url},
					{"add", "--", ".gitmodules"},
					{"submodule", "sync", "--quiet", "--", dst},
				}
				for _, s := range steps {
					if _, err := git.Run(ws.Root, s...); err != nil {
						return err
					}
				}
			}
			if ok, err := ws.UpdateAgent(); err != nil {
				return err
			} else if ok {
				fmt.Printf("  %s %s repository table\n", badge("update"), ws.Config.AgentFile)
			}
			fmt.Printf("  %s staged in the workspace: describe it in %s, then wp c\n",
				badge("next"), relPath(ws, ws.CommitFile(".")))
			return nil
		},
	}
	cmd.Flags().StringVar(&url, "url", "", "new remote URL (the repository was renamed upstream too)")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show the rename without doing it")
	return cmd
}

// alignSubmoduleName renames the submodule oldName to its path rel (the
// name wp repo add gives): .gitmodules and .git/config sections, the
// .git/modules directory and the gitdir/worktree links between them.
func alignSubmoduleName(ws *workspace.Workspace, oldName, rel string) error {
	if oldName == rel {
		return nil
	}
	if _, err := git.Run(ws.Root, "config", "--file", ".gitmodules", "--get", "submodule."+rel+".path"); err == nil {
		return nil // another submodule already uses that name: keep the old one
	}
	if _, err := git.Run(ws.Root, "config", "--file", ".gitmodules", "--rename-section", "submodule."+oldName, "submodule."+rel); err != nil {
		return err
	}
	if _, err := git.Run(ws.Root, "add", "--", ".gitmodules"); err != nil {
		return err
	}
	_, _ = git.Run(ws.Root, "config", "--rename-section", "submodule."+oldName, "submodule."+rel)

	gitDir, err := git.Run(ws.Root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	oldModules := filepath.Join(gitDir, "modules", filepath.FromSlash(oldName))
	newModules := filepath.Join(gitDir, "modules", filepath.FromSlash(rel))
	if _, err := os.Stat(oldModules); err != nil {
		return nil // the git directory lives in the work tree: nothing to move
	}
	if _, err := os.Stat(newModules); err == nil {
		return fmt.Errorf("%s already exists", newModules)
	}
	// Through a temporary name: the new directory may be inside the old one
	// (modules/ci -> modules/ci/pipelines).
	tmp := oldModules + ".wp-rename"
	if err := os.Rename(oldModules, tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(newModules), 0o755); err != nil {
		return err
	}
	if err := os.Rename(tmp, newModules); err != nil {
		return err
	}
	// Remove the parents of the old modules directory left empty.
	for d := filepath.Dir(oldModules); d != filepath.Join(gitDir, "modules"); d = filepath.Dir(d) {
		if os.Remove(d) != nil {
			break
		}
	}

	// Relative links, as git writes them for absorbed submodules.
	work := filepath.Join(ws.Root, filepath.FromSlash(rel))
	toGitDir, err := filepath.Rel(work, newModules)
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(work, ".git"), []byte("gitdir: "+filepath.ToSlash(toGitDir)+"\n"), 0o644); err != nil {
		return err
	}
	toWork, err := filepath.Rel(newModules, work)
	if err != nil {
		return err
	}
	_, err = git.Run(ws.Root, "config", "--file", filepath.Join(newModules, "config"), "core.worktree", filepath.ToSlash(toWork))
	return err
}

// moveCommitMessage renames the pending message of a moved repository.
func moveCommitMessage(ws *workspace.Workspace, src, dst string) {
	from, to := ws.CommitFile(src), ws.CommitFile(dst)
	if !fileExists(from) {
		return
	}
	if fileExists(to) {
		fmt.Printf("  %s %s kept: %s already exists\n", badge("warn"), relPath(ws, from), relPath(ws, to))
		return
	}
	if err := os.Rename(from, to); err == nil {
		fmt.Printf("  %s %s -> %s\n", badge("message"), relPath(ws, from), relPath(ws, to))
	}
}
