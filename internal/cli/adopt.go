package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newAdoptCmd() *cobra.Command {
	var (
		absorb bool
		url    string
		dryRun bool
	)
	cmd := &cobra.Command{
		Use:   "adopt [path...]",
		Short: "Register nested git repositories as submodules",
		Long: `Register git repositories found in the workspace but missing from
.gitmodules (the "orphan" repositories of wp project check). Without argument every
orphan is adopted. The origin remote becomes the submodule URL.

This is how an existing tree of plain clones becomes a submodule workspace:
  wp project new && wp repo adopt --absorb`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			targets, err := adoptTargets(ws, args)
			if err != nil {
				return err
			}
			if len(targets) == 0 {
				fmt.Println("nothing to adopt: every repository is a submodule")
				return nil
			}
			if url != "" && len(targets) != 1 {
				return fmt.Errorf("--url needs exactly one path")
			}
			failed := 0
			for _, rel := range targets {
				if err := adopt(ws, rel, url, absorb, dryRun); err != nil {
					fmt.Printf("  %s %s: %v\n", badge("skip"), rel, err)
					failed++
				}
			}
			if !dryRun {
				if _, err := ws.UpdateAgent(); err != nil {
					return err
				}
			}
			if failed > 0 {
				return &exitError{code: 1, msg: fmt.Sprintf("%d repository(ies) not adopted", failed)}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&absorb, "absorb", false, "move .git directories into the workspace .git/modules (git submodule absorbgitdirs)")
	cmd.Flags().StringVar(&url, "url", "", "submodule URL when the repository has no origin (one path only)")
	cmd.Flags().BoolVarP(&dryRun, "dry-run", "n", false, "show what would be adopted")
	return cmd
}

func adoptTargets(ws *workspace.Workspace, args []string) ([]string, error) {
	repos, err := ws.Repos()
	if err != nil {
		return nil, err
	}
	declared := map[string]bool{}
	for _, r := range repos {
		declared[r.Path] = true
	}
	if len(args) == 0 {
		nested, err := ws.NestedRepos()
		if err != nil {
			return nil, err
		}
		var out []string
		for _, p := range nested {
			if !declared[p] && !ws.Ignored(p) {
				out = append(out, p)
			}
		}
		return out, nil
	}
	var out []string
	for _, a := range args {
		rel, err := relToWorkspace(ws, a)
		if err != nil {
			return nil, err
		}
		if declared[rel] {
			fmt.Printf("  %s %s is already a submodule\n", dim("ok"), rel)
			continue
		}
		out = append(out, rel)
	}
	return out, nil
}

// relToWorkspace resolves a path given on the command line (relative to -C)
// into a slash path relative to the workspace root.
func relToWorkspace(ws *workspace.Workspace, p string) (string, error) {
	abs := p
	if !filepath.IsAbs(p) {
		base, err := filepath.Abs(g.dir)
		if err != nil {
			return "", err
		}
		abs = filepath.Join(base, p)
	}
	rel, err := filepath.Rel(ws.Root, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("%s is not inside the workspace %s", p, ws.Root)
	}
	return filepath.ToSlash(rel), nil
}

func adopt(ws *workspace.Workspace, rel, url string, absorb, dryRun bool) error {
	dir := filepath.Join(ws.Root, filepath.FromSlash(rel))
	if !git.IsRepo(dir) {
		return fmt.Errorf("not a git repository")
	}
	if url == "" {
		url = git.RemoteURL(dir, "origin")
	}
	if url == "" {
		return fmt.Errorf("no origin remote (git -C %s remote add origin <url>, or --url)", rel)
	}
	if !git.HasCommit(dir) {
		return fmt.Errorf("no commit yet")
	}
	addArgs := []string{"submodule", "add"}
	if st, err := git.GetStatus(dir); err == nil && st.Branch != "" {
		addArgs = append(addArgs, "-b", st.Branch)
	}
	addArgs = append(addArgs, "--", url, rel)
	note := ""
	if ws.KindOf(rel) == "" {
		note = yellow(" (outside the kinds of " + workspace.ManifestName + ")")
	}
	if dryRun {
		fmt.Printf("  %s %s <- %s%s\n", badge("would")+" adopt", rel, url, note)
		return nil
	}
	if _, err := git.Run(ws.Root, addArgs...); err != nil {
		return err
	}
	fmt.Printf("  %s %s <- %s%s\n", badge("adopt"), rel, url, note)
	if absorb {
		if _, err := git.Run(ws.Root, "submodule", "absorbgitdirs", "--", rel); err != nil {
			return err
		}
	}
	return nil
}
