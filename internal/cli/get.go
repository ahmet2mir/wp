package cli

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/git"
	"github.com/ahmet2mir/wp/internal/ui"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newGetCmd() *cobra.Command {
	var (
		branch       string
		jobs         int
		noSubmodules bool
	)
	cmd := &cobra.Command{
		Use:   "get <workspace git url> [project]",
		Short: "Clone an existing workspace as a project on this machine",
		Long: `Clone the git repository of a workspace into <root>/<project>/workspace,
its submodules, and create the init.dirs of the user configuration next to
it (config/, private/...). Submodules with a branch in .gitmodules are
checked out on it, as wp sync does. A repository without .wp.yaml gets
one ("project: <name>"), so that wp manages it; commit it with wp c.

  wp project get git@github.com:infrapi/workspace.git          # -> <root>/infrapi
  wp project get git@gitlab.example.com:team/ops-workspace.git # -> <root>/ops
  wp project get <url> my-name --branch develop

Without a project name, it comes from the URL: the repository name without
.git and a -workspace suffix, or its group when the repository is just
"workspace"; then the project of .wp.yaml wins when it differs.`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			root := defaultRoot()
			if err := os.MkdirAll(root, 0o755); err != nil {
				return err
			}
			url := args[0]
			name, explicit := "", len(args) == 2
			if explicit {
				name = args[1]
			} else {
				name = projectFromURL(url)
			}
			if err := validName(name); err != nil {
				return fmt.Errorf("project name from %s: %w (pass it as second argument)", url, err)
			}
			projectDir := filepath.Join(root, name)
			if _, err := os.Lstat(projectDir); err == nil {
				return fmt.Errorf("%s already exists (wp o %s, or wp project get %s <other-name>)", projectDir, name, url)
			}
			if err := os.MkdirAll(projectDir, 0o755); err != nil {
				return err
			}
			wsDir := filepath.Join(projectDir, "workspace")
			fmt.Fprintf(os.Stderr, "%s %s into %s\n", bold("get"), url, wsDir)

			cloneArgs := []string{"clone", "--quiet"}
			if branch != "" {
				cloneArgs = append(cloneArgs, "--branch", branch)
			}
			if err := ui.Spin("cloning "+url, func() error {
				_, err := git.Run(root, append(cloneArgs, "--", url, wsDir)...)
				return err
			}); err != nil {
				_ = os.RemoveAll(projectDir)
				return err
			}
			fmt.Printf("  %s workspace %s\n", badge("clone"), dim(url))

			// The project name recorded by the workspace wins over the guess.
			if declared := workspace.DeclaredProject(wsDir); declared != "" && declared != name && !explicit && validName(declared) == nil {
				target := filepath.Join(root, declared)
				if _, err := os.Lstat(target); err != nil {
					if err := os.Rename(projectDir, target); err != nil {
						return err
					}
					name, projectDir = declared, target
					wsDir = filepath.Join(projectDir, "workspace")
					fmt.Printf("  %s project %s (from %s)\n", badge("name"), name, workspace.ManifestName)
				} else {
					fmt.Printf("  %s %s declares project %q, but %s exists: kept %s\n", badge("warn"), workspace.ManifestName, declared, target, name)
				}
			}

			user, err := workspace.LoadUser()
			if err != nil {
				return err
			}
			for _, d := range user.Init.Dirs {
				if err := os.MkdirAll(filepath.Join(projectDir, filepath.FromSlash(d)), 0o755); err != nil {
					return err
				}
			}

			if !noSubmodules {
				update := []string{"submodule", "update", "--init", "--recursive"}
				if jobs > 0 {
					update = append(update, "--jobs", strconv.Itoa(jobs))
				}
				if err := ui.Spin("cloning the submodules", func() error {
					_, err := git.Run(wsDir, update...)
					return err
				}); err != nil {
					fmt.Printf("  %s some submodules could not be cloned (retry: wp sync): %s\n", badge("error"), firstLine(err))
				} else if subs, _ := git.Submodules(wsDir); len(subs) > 0 {
					fmt.Printf("  %s %d submodule(s)\n", badge("clone"), len(subs))
				}
				if subs, err := git.Submodules(wsDir); err == nil {
					for _, s := range subs {
						dir := filepath.Join(wsDir, filepath.FromSlash(s.Path))
						if s.Branch == "" || !git.IsRepo(dir) {
							continue
						}
						if _, err := git.Run(dir, "checkout", "--quiet", s.Branch); err != nil {
							fmt.Printf("  %s %s: cannot check out %s: %v\n", badge("warn"), s.Path, s.Branch, err)
						}
					}
				}
			}

			// The manifest marks the workspace as managed by wp: write it when
			// the cloned repository has none (left for the user to commit).
			manifest := filepath.Join(wsDir, workspace.ManifestName)
			if _, err := os.Stat(manifest); os.IsNotExist(err) {
				if err := os.WriteFile(manifest, []byte("project: "+name+"\n"), 0o644); err != nil {
					return err
				}
				fmt.Printf("  %s %s (the repository had none: commit it with wp c)\n",
					badge("create"), filepath.Join("workspace", workspace.ManifestName))
			} else if workspace.DeclaredProject(wsDir) == "" {
				// Without a name the project would not be known to wp.
				data, err := os.ReadFile(manifest)
				if err != nil {
					return err
				}
				if err := os.WriteFile(manifest, append([]byte("project: "+name+"\n"), data...), 0o644); err != nil {
					return err
				}
				fmt.Printf("  %s %s: project %s added (commit it with wp c)\n",
					badge("update"), filepath.Join("workspace", workspace.ManifestName), name)
			}
			ws, err := workspace.LoadAt(wsDir)
			if err != nil {
				return err
			}
			if _, err := ws.UpdateAgent(); err != nil {
				return err
			}
			checkSummary(ws)
			fmt.Printf("\nNext:\n  wp o %s\n  wp project check\n", name)
			return nil
		},
	}
	cmd.Flags().StringVarP(&branch, "branch", "b", "", "branch of the workspace to clone")
	cmd.Flags().IntVarP(&jobs, "jobs", "j", 8, "submodules cloned in parallel")
	cmd.Flags().BoolVar(&noSubmodules, "no-submodules", false, "clone the workspace only (wp sync clones the rest later)")
	return cmd
}

// projectFromURL guesses a project name from a workspace URL:
// .../infrapi/workspace.git -> infrapi, .../ops-workspace.git -> ops,
// .../platform.git -> platform.
func projectFromURL(url string) string {
	u := strings.SplitN(url, "?", 2)[0]
	u = strings.TrimSuffix(strings.TrimSuffix(u, "/"), ".git")
	if i := strings.Index(u, "://"); i >= 0 {
		u = u[i+3:]
	}
	u = strings.ReplaceAll(u, ":", "/") // scp-like git@host:group/repo
	u = strings.ReplaceAll(u, `\`, "/")
	segments := strings.Split(strings.Trim(path.Clean("/"+u), "/"), "/")
	base := segments[len(segments)-1]
	for _, suffix := range []string{"-workspace", "_workspace", ".workspace"} {
		if trimmed := strings.TrimSuffix(base, suffix); trimmed != base && trimmed != "" {
			return trimmed
		}
	}
	if base == "workspace" && len(segments) > 1 {
		return segments[len(segments)-2]
	}
	return base
}
