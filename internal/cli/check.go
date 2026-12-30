package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ahmet2mir/wp/internal/check"
	"github.com/ahmet2mir/wp/internal/ui"
)

// statusOptions are shared by project status and project check.
type statusOptions struct {
	jsonOut  bool
	quiet    bool
	jobs     int
	recorded bool
}

func (o *statusOptions) bind(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&o.jsonOut, "json", false, "JSON output")
	cmd.Flags().BoolVarP(&o.quiet, "quiet", "q", false, "only show repositories with warnings or errors")
	cmd.Flags().IntVarP(&o.jobs, "jobs", "j", 8, "parallel git processes")
	cmd.Flags().BoolVar(&o.recorded, "recorded", false, "report submodules whose HEAD is not the commit recorded by the workspace")
}

const findingsHelp = `  error  orphan       git repository not declared in .gitmodules
         missing      submodule declared but not checked out
         url          origin differs from the .gitmodules URL
  warn   dirty        uncommitted changes
         ahead/behind/diverged against the upstream
         no-upstream, no-origin, no-commit, layout (outside the kinds), remote
  info   untracked, stash, detached HEAD, message, pointer (--recorded)`

// runStatus checks the workspace and prints the reports; it returns the
// worst level found.
func runStatus(o *statusOptions, fetch bool) (check.Level, error) {
	ws, err := loadWorkspace()
	if err != nil {
		return check.OK, err
	}
	var reports []*check.Report
	run := func() error {
		reports, err = check.Run(ws, check.Options{Fetch: fetch, Jobs: o.jobs, Recorded: o.recorded})
		return err
	}
	if fetch && !o.jsonOut {
		err = ui.Spin("fetching and checking", run)
	} else {
		err = run()
	}
	if err != nil {
		return check.OK, err
	}
	worst := check.OK
	for _, r := range reports {
		if l := r.Level(); l > worst {
			worst = l
		}
	}
	if o.jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return worst, enc.Encode(reports)
	}
	printReports(reports, o.quiet)
	return worst, nil
}

func newStatusCmd() *cobra.Command {
	o := &statusOptions{}
	cmd := &cobra.Command{
		Use:     "status",
		Aliases: []string{"st"},
		Short:   "Show the state of every repository (local, no network)",
		Long: `Show the workspace and each repository: branch, sync state against the
last fetch, changes and findings. Local only, always exits 0: use
"wp project check" for a fresh, validating run (CI).

` + findingsHelp,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			_, err := runStatus(o, false)
			return err
		},
	}
	o.bind(cmd)
	return cmd
}

func newCheckCmd() *cobra.Command {
	o := &statusOptions{}
	var (
		noFetch bool
		strict  bool
	)
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate the workspace: fetch, then fail on errors (CI)",
		Long: `Fetch every repository, then check the workspace and each repository:

` + findingsHelp + `

Exit code: 0 when clean, 1 on errors, 2 on warnings with --strict.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			worst, err := runStatus(o, !noFetch)
			if err != nil {
				return err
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
	o.bind(cmd)
	cmd.Flags().BoolVar(&noFetch, "no-fetch", false, "do not fetch first (use the last fetched state)")
	cmd.Flags().BoolVar(&strict, "strict", false, "exit 2 on warnings")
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
				details = append(details, fmt.Sprintf("  %s %s: %s", badge(f.Level.String()), r.Path, f.Message))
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
