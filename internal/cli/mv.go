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

func newMvCmd() *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "mv <repo> <kind>[/<name>]",
		Short: "Move a repository into the directory of a kind",
		Long: `Move a submodule into the directory of a kind with git mv, which also
updates .gitmodules; the submodule name follows the new path and the
pending commit message is renamed. The name defaults to the current one.

  wp repo mv deploy/chart/infrapi chart       # -> deploy/charts/infrapi
  wp repo mv ci ci/pipelines                  # ci/ was a repository: -> ci/pipelines
  wp repo mv code/old-name code/new-name      # rename

Nothing is committed: the move is staged in the workspace (write
.commits/workspace.txt, then wp c).`,
		Args: cobra.ExactArgs(2),
		ValidArgsFunction: func(cmd *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
			ws, err := loadWorkspace()
			if err != nil {
				return nil, cobra.ShellCompDirectiveNoFileComp
			}
			if len(args) == 0 {
				repos, _ := ws.Repos()
				var paths []string
				for _, r := range repos {
					paths = append(paths, r.Path)
				}
				return paths, cobra.ShellCompDirectiveNoFileComp
			}
			return ws.KindNames(), cobra.ShellCompDirectiveNoFileComp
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
			kindName, name, _ := strings.Cut(args[1], "/")
			kind, err := ws.Kind(kindName)
			if err != nil {
				return err
			}
			if name == "" {
				name = path.Base(src)
			}
			if err := validName(name); err != nil {
				return err
			}
			dst := path.Join(kind.Path, name)
			if dst == src {
				fmt.Printf("%s is already %s\n", src, dst)
				return nil
			}
			absDst := filepath.Join(ws.Root, filepath.FromSlash(dst))
			if _, err := os.Lstat(absDst); err == nil {
				return fmt.Errorf("%s already exists", dst)
			}
			fmt.Printf("%s %s -> %s\n", badge("move"), src, bold(dst))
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
			if err := moveRepo(ws, src, dst); err != nil {
				return err
			}
			if err := alignSubmoduleName(ws, repo.Name, dst); err != nil {
				return err
			}
			dropGitkeep(ws, kind.Path)
			pruneEmptyParents(ws, src)
			moveCommitMessage(ws, src, dst)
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
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show the move without doing it")
	return cmd
}

// findRepo returns the path of the submodule designated by arg (path,
// name or kind/name, or a path relative to the current directory).
func findRepo(ws *workspace.Workspace, arg string) (string, error) {
	repos, err := ws.Repos()
	if err != nil {
		return "", err
	}
	candidates := []string{strings.TrimSuffix(arg, "/")}
	if rel, err := relToWorkspace(ws, arg); err == nil {
		candidates = append(candidates, rel)
	}
	var matches []string
	for _, r := range repos {
		for _, c := range candidates {
			if matchRepo(r, c) {
				matches = append(matches, r.Path)
				break
			}
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("no submodule matches %q (see wp repo list)", arg)
	case 1:
		return matches[0], nil
	}
	return "", fmt.Errorf("%q is ambiguous: %s", arg, strings.Join(matches, ", "))
}

// moveRepo runs git mv, through a temporary name when dst is inside src
// (ci -> ci/pipelines).
func moveRepo(ws *workspace.Workspace, src, dst string) error {
	if strings.HasPrefix(dst, src+"/") {
		tmp := src + ".wp-mv"
		if _, err := os.Lstat(filepath.Join(ws.Root, filepath.FromSlash(tmp))); err == nil {
			return fmt.Errorf("%s exists, remove it first", tmp)
		}
		if _, err := git.Run(ws.Root, "mv", "--", src, tmp); err != nil {
			return err
		}
		src = tmp
	}
	if err := os.MkdirAll(filepath.Join(ws.Root, filepath.FromSlash(path.Dir(dst))), 0o755); err != nil {
		return err
	}
	_, err := git.Run(ws.Root, "mv", "--", src, dst)
	return err
}

// pruneEmptyParents removes the directories left empty above a moved
// repository; kind directories are kept (with a .gitkeep).
func pruneEmptyParents(ws *workspace.Workspace, rel string) {
	kinds := map[string]bool{}
	for _, k := range ws.Config.Kinds {
		kinds[k.Path] = true
	}
	for dir := path.Dir(rel); dir != "." && dir != "/"; dir = path.Dir(dir) {
		abs := filepath.Join(ws.Root, filepath.FromSlash(dir))
		if kinds[dir] {
			_ = ensureDir(abs)
			return
		}
		if err := os.Remove(abs); err != nil { // fails when not empty
			return
		}
	}
}

// dropGitkeep removes the placeholder of a kind directory that now holds a
// repository, from the index too when it was tracked.
func dropGitkeep(ws *workspace.Workspace, kindPath string) {
	keep := path.Join(kindPath, ".gitkeep")
	abs := filepath.Join(ws.Root, filepath.FromSlash(keep))
	if info, err := os.Stat(abs); err != nil || info.Size() != 0 {
		return
	}
	if _, err := git.Run(ws.Root, "rm", "--quiet", "--", keep); err != nil {
		_ = os.Remove(abs) // not tracked
	}
}
