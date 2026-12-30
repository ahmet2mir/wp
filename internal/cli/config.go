package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/ahmet2mir/wp/assets"
	"github.com/ahmet2mir/wp/internal/workspace"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "config",
		Short: "Show the effective configuration (user config merged with the workspace)",
		Long: `Settings come from, lowest to highest priority:

  1. built-in defaults (branch main, the standard kinds, agent claude)
  2. ~/.config/wp/config.yaml ($WP_CONFIG): root, agent(s), remote,
     branch, template_dirs, kinds
  3. the .wp.yaml of the workspace: any of remote, branch, template_dirs,
     kinds (added or replaced by name), ignore, agent

"wp config" prints the result for the current directory.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			user, err := workspace.LoadUser()
			if err != nil {
				return err
			}
			path := workspace.UserConfigPath()
			state := "not found, built-in defaults (create it: wp config init)"
			if _, err := os.Stat(path); err == nil {
				state = "loaded"
			}
			fmt.Printf("# user config: %s (%s)\n", path, state)
			fmt.Printf("# projects root: %s\n", defaultRoot())

			out := struct {
				Project  string                       `yaml:"project,omitempty"`
				Agents   map[string]workspace.Command `yaml:"agents,omitempty"`
				Settings workspace.Settings           `yaml:",inline"`
			}{Agents: user.Agents}
			if ws, err := loadWorkspace(); err == nil {
				fmt.Printf("# workspace: %s\n", filepath.Join(ws.Root, workspace.ManifestName))
				out.Project, out.Settings = ws.Config.Project, ws.Config.Settings
			} else {
				fmt.Println("# workspace: none (outside a workspace)")
				out.Settings = workspace.Effective(user.Settings, workspace.Settings{})
			}
			if ws, err := loadWorkspace(); err == nil {
				for _, p := range ws.RemoteProblems() {
					fmt.Printf("# %s %s\n", yellow("warning:"), p)
				}
			}
			enc := yaml.NewEncoder(os.Stdout)
			enc.SetIndent(2)
			if err := enc.Encode(out); err != nil {
				return err
			}
			return enc.Close()
		},
	}

	var force bool
	initCmd := &cobra.Command{
		Use:   "init",
		Short: "Write a commented ~/.config/wp/config.yaml",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			path := workspace.UserConfigPath()
			if _, err := os.Stat(path); err == nil && !force {
				return fmt.Errorf("%s already exists (--force overwrites it)", path)
			}
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(path, assets.UserConfig, 0o644); err != nil {
				return err
			}
			fmt.Printf("%s %s\n", badge("create"), path)
			return nil
		},
	}
	initCmd.Flags().BoolVar(&force, "force", false, "overwrite an existing file")

	editCmd := &cobra.Command{
		Use:   "edit",
		Short: "Open the user config in $EDITOR (created first when missing)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			path := workspace.UserConfigPath()
			if _, err := os.Stat(path); os.IsNotExist(err) {
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(path, assets.UserConfig, 0o644); err != nil {
					return err
				}
			}
			editor := strings.Fields(os.Getenv("VISUAL"))
			if len(editor) == 0 {
				editor = strings.Fields(os.Getenv("EDITOR"))
			}
			if len(editor) == 0 {
				editor = []string{defaultEditor()}
			}
			// "code -w" style values: the first field is the program.
			c := exec.Command(editor[0], append(editor[1:], path)...)
			c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := c.Run(); err != nil {
				return err
			}
			_, err := workspace.LoadUser() // validate
			return err
		},
	}
	showCmd := &cobra.Command{
		Use:   "show",
		Short: "Show the effective configuration (the default)",
		Args:  cobra.NoArgs,
		RunE:  cmd.RunE,
	}
	cmd.AddCommand(showCmd, initCmd, editCmd)
	return cmd
}
