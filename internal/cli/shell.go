package cli

import (
	"fmt"
	"runtime"

	"github.com/spf13/cobra"
)

// posixFunction wraps the wp binary so that `wp o` / `wp o` change the
// directory of the current shell. It works in bash and zsh.
const posixFunction = `# wp shell integration (bash, zsh): eval "$(wp shell)"
wp() {
  local __wp_n=0
  case "$1" in
    o) __wp_n=1 ;;
    p|project) case "$2" in o|open) __wp_n=2 ;; esac ;;
  esac
  if [ "$__wp_n" -eq 0 ]; then command wp "$@"; return; fi
  shift "$__wp_n"
  case " $* " in
    *" -h "*|*" --help "*|*" --path "*) command wp project open "$@" ;;
    *) local __wp_dir
       __wp_dir="$(command wp project open --path "$@")" && cd "$__wp_dir" ;;
  esac
}
`

// powershellFunction is the PowerShell equivalent (Windows PowerShell 5.1
// and PowerShell 7 on any OS).
const powershellFunction = `# wp shell integration (PowerShell): add to $PROFILE
#   Invoke-Expression (& wp shell powershell | Out-String)
function wp {
  $wpExe = (Get-Command wp -CommandType Application | Select-Object -First 1).Source
  $skip = 0
  if ($args.Count -gt 0 -and $args[0] -eq 'o') { $skip = 1 }
  elseif ($args.Count -gt 1 -and ($args[0] -eq 'p' -or $args[0] -eq 'project') -and ($args[1] -eq 'o' -or $args[1] -eq 'open')) { $skip = 2 }
  $passThrough = $args -contains '-h' -or $args -contains '--help' -or $args -contains '--path'
  if ($skip -gt 0 -and -not $passThrough) {
    $rest = @($args | Select-Object -Skip $skip)
    $dir = & $wpExe project open --path @rest
    if ($LASTEXITCODE -eq 0 -and $dir) { Set-Location -LiteralPath ($dir | Select-Object -Last 1) }
  } else {
    & $wpExe @args
  }
}
`

func newShellCmd() *cobra.Command {
	return &cobra.Command{
		Use:       "shell [bash|zsh|powershell]",
		Short:     "Print the shell function that makes wp o a real cd",
		ValidArgs: []string{"bash", "zsh", "powershell", "pwsh"},
		Long: `Print a "wp" shell function wrapping the binary: "wp o <project>" and
"wp project open <project>" then change the directory of the current shell
instead of starting a sub-shell. Every other command goes to the binary.

  # ~/.bashrc or ~/.zshrc
  eval "$(wp shell)"
  source <(wp completion bash)          # completion also applies to the function

  # PowerShell ($PROFILE), Windows or not
  Invoke-Expression (& wp shell powershell | Out-String)
  wp completion powershell | Out-String | Invoke-Expression

Default: powershell on Windows, bash elsewhere (the function also works in zsh).`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			shell := "bash"
			if runtime.GOOS == "windows" {
				shell = "powershell"
			}
			if len(args) == 1 {
				shell = args[0]
			}
			switch shell {
			case "bash", "zsh", "sh":
				fmt.Print(posixFunction)
			case "powershell", "pwsh":
				fmt.Print(powershellFunction)
			default:
				return fmt.Errorf("unsupported shell %q (bash, zsh, powershell)", shell)
			}
			return nil
		},
	}
}
