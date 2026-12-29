//go:build windows

package cli

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
)

// replaceProcess runs the command as a child (Windows has no exec), wired
// to the same console, and exits with its status. Ctrl+C goes to the child
// only.
func replaceProcess(bin string, argv, env []string) error {
	cmd := exec.Command(bin, argv[1:]...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	signal.Ignore(os.Interrupt)
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	if err != nil {
		return err
	}
	os.Exit(0)
	return nil
}

// defaultShell is the interactive shell `wp open` starts without the shell
// function: PowerShell 7 (pwsh), Windows PowerShell, else %ComSpec% (cmd).
func defaultShell() []string {
	for _, sh := range []string{"pwsh.exe", "powershell.exe"} {
		if p, err := exec.LookPath(sh); err == nil {
			return []string{p, "-NoLogo"}
		}
	}
	if cs := os.Getenv("ComSpec"); cs != "" {
		return []string{cs}
	}
	return []string{"cmd.exe"}
}

// defaultEditor is used by `wp config edit` without $VISUAL or $EDITOR.
func defaultEditor() string { return "notepad" }
