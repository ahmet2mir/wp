package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/check"
)

func newCheckCmd() *cobra.Command {
	var (
		fetch    bool
		jsonOut  bool
		quiet    bool
		strict   bool
		jobs     int
		recorded bool
	)
	cmd := &cobra.Command{
		Use:     "check",
		Aliases: []string{"status", "st"},
		Short:   "Check that every repository is declared, present and in sync",
		Long: `Check the workspace and each of its repositories:

  error  orphan       git repository not declared in .gitmodules
         missing      submodule declared but not checked out
         url          origin differs from the .gitmodules URL
  warn   dirty        uncommitted changes
         ahead/behind/diverged against the upstream (use --fetch for fresh data)
         no-upstream, no-origin, no-commit, layout (outside the kinds)
  info   untracked, stash, detached HEAD, pointer (--recorded)

Exit code: 0 when clean, 1 on errors, 2 on warnings with --strict.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			ws, err := loadWorkspace()
			if err != nil {
				return err
			}
			reports, err := check.Run(ws, check.Options{Fetch: fetch, Jobs: jobs, Recorded: recorded})
			if err != nil {
				return err
			}
			worst := check.OK
			for _, r := range reports {
				if l := r.Level(); l > worst {
					worst = l
				}
			}
			if jsonOut {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				if err := enc.Encode(reports); err != nil {
					return err
				}
			} else {
				printReports(reports, quiet)
			}
			switch {
			case worst == check.Error:
				return &exitError{code: 1, msg: "workspace has errors"}
			case worst == check.Warn && strict:
				return &exitError{code: 2, msg: "workspace has warnings"}
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&fetch, "fetch", "f", false, "git fetch every repository before checking")
	cmd.Flags().BoolVar(&jsonOut, "json", false, "JSON output")
	cmd.Flags().BoolVarP(&quiet, "quiet", "q", false, "only show repositories with warnings or errors")
	cmd.Flags().BoolVar(&strict, "strict", false, "exit 2 on warnings")
	cmd.Flags().IntVarP(&jobs, "jobs", "j", 8, "parallel git processes")
	cmd.Flags().BoolVar(&recorded, "recorded", false, "report submodules whose HEAD is not the commit recorded by the workspace")
	return cmd
}

func printReports(reports []*check.Report, quiet bool) {
	t := &table{}
	t.add(dim(""), dim("REPOSITORY"), dim("KIND"), dim("BRANCH"), dim("SYNC"), dim("CHANGES"), dim("NOTES"))
	counts := map[check.Level]int{}
	for _, r := range reports {
		lvl := r.Level()
		counts[lvl]++
		if quiet && lvl < check.Warn {
			continue
		}
		branch := r.Branch
		if branch == "" && len(r.Findings) == 0 {
			branch = "-"
		}
		sync := ""
		if r.Upstream != "" {
			sync = "="
			if r.Ahead > 0 || r.Behind > 0 {
				sync = fmt.Sprintf("↑%d ↓%d", r.Ahead, r.Behind)
			}
		}
		changes := ""
		if r.Changed > 0 {
			changes = fmt.Sprintf("~%d", r.Changed)
		}
		if r.Untracked > 0 {
			changes = strings.TrimSpace(changes + fmt.Sprintf(" ?%d", r.Untracked))
		}
		var notes []string
		for _, f := range r.Findings {
			notes = append(notes, levelColor(f.Level, f.Code))
		}
		name := r.Path
		if name == "." {
			name = "(workspace)"
		}
		t.add(levelIcon(lvl), name, r.Kind, branch, sync, changes, strings.Join(notes, " "))
	}
	t.print()

	var details []string
	for _, r := range reports {
		for _, f := range r.Findings {
			if f.Level >= check.Warn {
				details = append(details, fmt.Sprintf("  %s %s: %s", levelColor(f.Level, f.Level.String()), r.Path, f.Message))
			}
		}
	}
	if len(details) > 0 {
		fmt.Println()
		fmt.Println(strings.Join(details, "\n"))
	}
	fmt.Printf("\n%d repositories: %s, %s, %s\n", len(reports),
		green(fmt.Sprintf("%d ok", counts[check.OK]+counts[check.Info])),
		yellow(fmt.Sprintf("%d warning", counts[check.Warn])),
		red(fmt.Sprintf("%d error", counts[check.Error])))
}

func levelIcon(l check.Level) string {
	switch l {
	case check.Error:
		return red("✗")
	case check.Warn:
		return yellow("!")
	}
	return green("✓")
}

func levelColor(l check.Level, s string) string {
	switch l {
	case check.Error:
		return red(s)
	case check.Warn:
		return yellow(s)
	case check.Info:
		return dim(s)
	}
	return s
}
