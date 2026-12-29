package cli

import (
	"os"
	"path/filepath"

	"github.com/ahmet2mir/wp/internal/workspace"
)

// defaultRoot is $WP_ROOT, else root of the user config, else
// ~/workspaces/projects.
func defaultRoot() string {
	if r := os.Getenv("WP_ROOT"); r != "" {
		return workspace.ExpandHome(r)
	}
	if cfg, err := workspace.LoadUser(); err == nil && cfg.Root != "" {
		return cfg.Root
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "workspaces", "projects")
}
