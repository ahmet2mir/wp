package cli

import (
	"fmt"

	"github.com/spf13/cobra"
)

// shellFunction wraps the wp binary so that `wp open` / `wp o` change the
// directory of the current shell. It works in bash and zsh.
const shellFunction = `# wp shell integration: eval "$(wp shell)"
wp() {
  case "$1" in
    o|open)
      shift
      case " $* " in
        *" -h "*|*" --help "*|*" --path "*) command wp open "$@" ;;
        *) local __wp_dir
           __wp_dir="$(command wp open --path "$@")" && cd "$__wp_dir" ;;
      esac
      ;;
    *) command wp "$@" ;;
  esac
}
`

func newShellCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "shell",
		Short: "Print the shell function that makes wp open a real cd (bash, zsh)",
		Long: `Print a "wp" shell function wrapping the binary: "wp open <project>" and
"wp o <project>" then change the directory of the current shell instead of
starting a sub-shell. Every other command goes to the binary.

  # ~/.bashrc or ~/.zshrc
  eval "$(wp shell)"
  source <(wp completion bash)    # completion also applies to the function`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			fmt.Print(shellFunction)
			return nil
		},
	}
}
