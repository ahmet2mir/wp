package cli

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/check"
	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newSyncCmd() *cobra.Command {
	var (
		noPull bool
		jobs   int
	)
	cmd := &cobra.Command{
		Use:   "sync",
		Short: "Clone missing submodules and fast-forward every repository",
		Long: `Bring the workspace up to date without ever losing work:

  1. fast-forward the workspace itself (when clean);
  2. git submodule sync, then clone the missing submodules and check out
     their tracked branch (.gitmodules "branch");
  3. fetch every repository and fast-forward the clean ones that are only
     behind their upstream. Dirty, diverged or detached repositories are
     reported and left alone.

wp sync never runs "git submodule update" on a checked-out repository, so
local branches and commits are never reset.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			if !noPull {
				var status string
				_ = ui.Spin("fetching the workspace", func() error { status = fastForward(ws.Root); return nil })
				printSync(".", status)
			}
			if _, err := git.Run(ws.Root, "submodule", "sync", "--quiet"); err != nil {
				return err
			}
			repos, err := ws.Repos()
			if err != nil {
				return err
			}
			var present []workspace.Repo
			for _, r := range repos {
				dir := filepath.Join(ws.Root, filepath.FromSlash(r.Path))
				if git.IsRepo(dir) {
					present = append(present, r)
					continue
				}
				if err := ui.Spin("cloning "+r.Path, func() error {
					_, err := git.Run(ws.Root, "submodule", "update", "--init", "--", r.Path)
					return err
				}); err != nil {
					fmt.Printf("  %s %s: %s\n", badge("error"), r.Path, firstLine(err))
					continue
				}
				fmt.Printf("  %s %s\n", badge("clone"), r.Path)
				if r.Branch != "" {
					if _, err := git.Run(dir, "checkout", "--quiet", r.Branch); err != nil {
						fmt.Printf("  %s %s: %v\n", badge("warn"), r.Path, err)
					}
				}
			}
			if noPull {
				return nil
			}
			results := make([]string, len(present))
			_ = ui.Spin(fmt.Sprintf("fetching %d repositories", len(present)), func() error {
				sem := make(chan struct{}, max(jobs, 1))
				var wg sync.WaitGroup
				for i, r := range present {
					wg.Add(1)
					sem <- struct{}{}
					go func() {
						defer wg.Done()
						defer func() { <-sem }()
						results[i] = fastForward(filepath.Join(ws.Root, filepath.FromSlash(r.Path)))
					}()
				}
				wg.Wait()
				return nil
			})
			for i, r := range present {
				printSync(r.Path, results[i])
			}
			_, err = ws.UpdateAgent()
			return err
		},
	}
	cmd.Flags().BoolVar(&noPull, "no-pull", false, "only clone missing submodules")
	cmd.Flags().IntVarP(&jobs, "jobs", "j", 8, "parallel git processes")
	return cmd
}

// fastForward fetches dir and fast-forwards it when that is safe. It returns
// a short status: "updated ...", "up to date", or "skip: <reason>".
func fastForward(dir string) string {
	st, err := git.GetStatus(dir)
	if err != nil {
		return "error: " + check.FirstLine(err.Error())
	}
	switch {
	case st.Detached():
		return "skip: detached HEAD"
	case st.Upstream == "":
		return "skip: no upstream (not pushed yet?)"
	}
	if _, err := git.Run(dir, "fetch", "--quiet", "--prune"); err != nil {
		return "error: " + check.FirstLine(err.Error())
	}
	if st, err = git.GetStatus(dir); err != nil {
		return "error: " + check.FirstLine(err.Error())
	}
	switch {
	case st.Behind == 0:
		if st.Ahead > 0 {
			return fmt.Sprintf("up to date (%d to push)", st.Ahead)
		}
		return "up to date"
	case st.Ahead > 0:
		return fmt.Sprintf("skip: diverged (%d ahead, %d behind)", st.Ahead, st.Behind)
	case st.Changed > 0:
		return fmt.Sprintf("skip: dirty, %d commit(s) to pull", st.Behind)
	}
	if _, err := git.Run(dir, "merge", "--ff-only", "--quiet", "@{u}"); err != nil {
		return "error: " + check.FirstLine(err.Error())
	}
	return fmt.Sprintf("updated (%d commit(s))", st.Behind)
}

func printSync(path, status string) {
	if path == "." {
		path = "(workspace)"
	}
	label := green("ok   ")
	switch {
	case strings.HasPrefix(status, "updated"):
		label = blue("pull ")
	case strings.HasPrefix(status, "skip"):
		label = yellow("skip ")
	case strings.HasPrefix(status, "error"):
		label = badge("error")
	}
	fmt.Printf("  %s %s %s\n", label, path, dim(status))
}
