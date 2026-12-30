package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

// projectArg returns the project a command acts on: its argument, else
// --project, else the workspace containing the current directory.
func projectArg(args []string) (name, projectDir string, err error) {
	switch {
	case len(args) > 0 && args[0] != ".":
		name = args[0]
	case g.project != "":
		name = g.project
	default:
		root, err := workspace.Find(g.dir)
		if err != nil {
			return "", "", fmt.Errorf("no project given and %w", err)
		}
		projectDir = filepath.Dir(root)
		return filepath.Base(projectDir), projectDir, nil
	}
	if err := validName(name); err != nil {
		return "", "", err
	}
	wsDir, err := workspace.FindProject(defaultRoot(), name)
	if err != nil {
		return "", "", err
	}
	return name, filepath.Dir(wsDir), nil
}

func newProjectDelCmd() *cobra.Command {
	var (
		all   bool
		force bool
		yes   bool
	)
	cmd := &cobra.Command{
		Use:     "del [project]",
		Aliases: []string{"rm"},
		Short:   "Delete a project's workspace (and its init.dirs with --all)",
		Long: `Delete <root>/<project>/workspace: the superproject and every repository
in it. The init.dirs next to it (config/, private/...) are kept unless
--all is given; the project directory goes when it is left empty.

Refused when work would be lost in the workspace or any repository:
uncommitted or untracked changes, commits on no remote, a stash, or
pending commit messages; --force deletes anyway. Confirm by typing the
project name (-y skips it, required without a terminal). Remote
repositories are never touched.

  wp project del infrapi
  wp project del -p infrapi --all`,
		Args:              cobra.MaximumNArgs(1),
		ValidArgsFunction: completeProjects,
		RunE: func(cmd *cobra.Command, args []string) error {
			name, projectDir, err := projectArg(args)
			if err != nil {
				return err
			}
			wsDir := filepath.Join(projectDir, "workspace")

			var risks []string
			for _, r := range lossRisks(wsDir) {
				risks = append(risks, "(workspace): "+r)
			}
			if ws, err := workspace.LoadAt(wsDir); err == nil {
				if pending, _ := ws.PendingMessages(); len(pending) > 0 {
					risks = append(risks, fmt.Sprintf("(workspace): %d pending commit message(s)", len(pending)))
				}
			}
			if subs, err := git.Submodules(wsDir); err == nil {
				for _, s := range subs {
					for _, r := range lossRisks(filepath.Join(wsDir, filepath.FromSlash(s.Path))) {
						risks = append(risks, s.Path+": "+r)
					}
				}
			}
			if len(risks) > 0 && !force {
				return fmt.Errorf("work would be lost (--force deletes anyway):\n  %s", strings.Join(risks, "\n  "))
			}

			targets := []string{wsDir}
			if all {
				user, err := workspace.LoadUser()
				if err != nil {
					return err
				}
				for _, d := range user.Init.Dirs {
					targets = append(targets, filepath.Join(projectDir, filepath.FromSlash(d)))
				}
			}
			for _, t := range targets {
				if fileExists(t) {
					fmt.Printf("  %s %s\n", badge("delete"), t)
				}
			}
			if !yes {
				if !ui.CanPrompt() {
					return fmt.Errorf("confirmation needed: run it in a terminal or pass -y")
				}
				ok, err := ui.ConfirmName(fmt.Sprintf("Delete project %s?", name), name)
				if err != nil && err != ui.ErrCancelled {
					return err
				}
				if !ok {
					fmt.Println("cancelled")
					return nil
				}
			}
			for _, t := range targets {
				if err := os.RemoveAll(t); err != nil {
					return err
				}
			}
			if entries, err := os.ReadDir(projectDir); err == nil && len(entries) == 0 {
				_ = os.Remove(projectDir)
			}
			fmt.Printf("%s project %s deleted\n", badge("delete"), bold(name))
			if cwd, err := os.Getwd(); err == nil && strings.HasPrefix(cwd+string(os.PathSeparator), wsDir+string(os.PathSeparator)) {
				fmt.Printf("  %s your shell was inside it: cd elsewhere\n", badge("note"))
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "also delete the init.dirs of the project (config/, private/...)")
	cmd.Flags().BoolVarP(&force, "force", "f", false, "delete even when uncommitted or unpushed work would be lost")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "do not ask for confirmation")
	return cmd
}
