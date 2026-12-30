package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newCommitCmd() *cobra.Command {
	var (
		all    bool
		dryRun bool
		edit   bool
		noAdd  bool
	)
	cmd := &cobra.Command{
		Use:     "commit [repo...]",
		Aliases: []string{"c"},
		Short:   "Commit the prepared messages of .commits/ (git add -A && git commit -F)",
		Long: `Commit with the messages prepared in .commits/ (by an agent, see AGENT.md):

  code/gateway       -> .commits/code-gateway.txt
  deploy/charts/gw   -> .commits/deploy-charts-gw.txt
  the workspace      -> .commits/workspace.txt

For each repository: git add -A, git commit -F <message>, and the message
is removed once the commit succeeded (kept when it fails, so nothing is
lost). The workspace is committed last, so it records the new submodule
commits.

  wp c                     # in a repository: that one; at the workspace root: all
  wp c --all               # every pending message
  wp c gateway workspace   # some repositories (name, path, kind/name, workspace)
  wp c -n                  # list the pending messages
  wp c -e                  # review each message in the editor`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			pending, err := ws.PendingMessages()
			if err != nil {
				return err
			}
			targets, err := commitTargets(ws, pending, args, all)
			if err != nil {
				return err
			}
			if len(targets) == 0 {
				fmt.Printf("no prepared message in %s/\n", ws.Config.CommitsDir)
				return nil
			}
			failed := 0
			for _, p := range targets {
				name := p.Path
				if name == "." {
					name = "(workspace)"
				}
				fmt.Printf("%s %s  %s\n", blue("»"), bold(name), dim(subject(p.File)))
				if dryRun {
					continue
				}
				dir := filepath.Join(ws.Root, filepath.FromSlash(p.Path))
				if !noAdd {
					if _, err := git.Run(dir, "add", "-A"); err != nil {
						fmt.Printf("  %s %v\n", badge("error"), err)
						failed++
						continue
					}
				}
				commitArgs := []string{"commit", "-F", p.File}
				if edit {
					commitArgs = append(commitArgs, "--edit")
				}
				if err := git.RunStream(dir, commitArgs...); err != nil {
					fmt.Printf("  %s commit failed, message kept in %s\n", badge("error"), relPath(ws, p.File))
					failed++
					continue
				}
				if err := os.Remove(p.File); err != nil {
					return err
				}
			}
			if failed > 0 {
				return &exitError{code: 1, msg: fmt.Sprintf("%d commit(s) failed", failed)}
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "commit every pending message")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "list the pending messages, commit nothing")
	cmd.Flags().BoolVarP(&edit, "edit", "e", false, "open each message in the editor before committing")
	cmd.Flags().BoolVar(&noAdd, "no-add", false, "commit the index as is (no git add -A)")
	return cmd
}

func commitTargets(ws *workspace.Workspace, pending []workspace.PendingMessage, args []string, all bool) ([]workspace.PendingMessage, error) {
	var orphans []string
	known := pending[:0:0]
	for _, p := range pending {
		if p.Path == "" {
			orphans = append(orphans, relPath(ws, p.File))
			continue
		}
		known = append(known, p)
	}
	if len(orphans) > 0 {
		fmt.Fprintf(os.Stderr, "%s no repository for %s\n", badge("warn"), strings.Join(orphans, ", "))
	}

	if len(args) == 0 && !all {
		// Inside a repository: only that one, like `git cmi`.
		cwd, err := filepath.Abs(g.dir)
		if err != nil {
			return nil, err
		}
		if rel, err := filepath.Rel(ws.Root, cwd); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			repos, err := ws.Repos()
			if err != nil {
				return nil, err
			}
			rel = filepath.ToSlash(rel)
			for _, r := range repos {
				if rel == r.Path || strings.HasPrefix(rel, r.Path+"/") {
					args = []string{r.Path}
				}
			}
		}
	}
	if len(args) == 0 {
		return known, nil
	}

	repos, err := ws.Repos()
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, a := range args {
		if a == "." || a == workspace.WorkspaceMessage {
			want["."] = true
			continue
		}
		found := false
		for _, r := range repos {
			if matchRepo(r, a) {
				want[r.Path] = true
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("no repository matches %q", a)
		}
	}
	var out []workspace.PendingMessage
	for _, p := range known {
		if want[p.Path] {
			out = append(out, p)
			delete(want, p.Path)
		}
	}
	for p := range want {
		fmt.Fprintf(os.Stderr, "%s no message for %s (expected %s)\n", badge("warn"), p, relPath(ws, ws.CommitFile(p)))
	}
	return out, nil
}

// subject returns the first line of a message file.
func subject(file string) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	if s.Scan() {
		return s.Text()
	}
	return ""
}

func relPath(ws *workspace.Workspace, p string) string {
	if rel, err := filepath.Rel(ws.Root, p); err == nil {
		return rel
	}
	return p
}
