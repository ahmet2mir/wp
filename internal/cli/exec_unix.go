//go:build !windows

package cli

import (
	"os"
	"syscall"
)

// replaceProcess replaces wp with the command: same terminal, same signals,
// the shell gets the command's exit status directly.
func replaceProcess(bin string, argv, env []string) error {
	return syscall.Exec(bin, argv, env)
}

// defaultShell is the interactive shell `wp open` starts without the shell
// function: $SHELL, else /bin/sh.
func defaultShell() []string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return []string{sh}
	}
	return []string{"/bin/sh"}
}

// defaultEditor is used by `wp config edit` without $VISUAL or $EDITOR.
func defaultEditor() string { return "vi" }
