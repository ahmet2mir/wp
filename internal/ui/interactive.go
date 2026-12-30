package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/huh/spinner"
)

// ErrCancelled is returned when the user aborts a form (Esc, Ctrl+C).
var ErrCancelled = errors.New("cancelled")

// CanPrompt reports whether forms can be shown: stdin and stderr are
// terminals.
func CanPrompt() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stderr)
}

func theme() *huh.Theme {
	if !color {
		return huh.ThemeBase()
	}
	return huh.ThemeCharm()
}

func runForm(fields ...huh.Field) error {
	err := huh.NewForm(huh.NewGroup(fields...)).
		WithTheme(theme()).
		WithShowHelp(false).
		WithOutput(os.Stderr).
		WithAccessible(os.Getenv("ACCESSIBLE") != "").
		Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return ErrCancelled
	}
	return err
}

// Confirm asks a yes/no question, default no.
func Confirm(title, affirmative string) (bool, error) {
	ok := false
	err := runForm(huh.NewConfirm().
		Title(title).
		Affirmative(affirmative).
		Negative("Cancel").
		Value(&ok))
	return ok && err == nil, err
}

// ConfirmName asks the user to type name to confirm a destructive action.
func ConfirmName(title, name string) (bool, error) {
	typed := ""
	err := runForm(huh.NewInput().
		Title(title).
		Description(fmt.Sprintf("Type %q to confirm.", name)).
		Value(&typed))
	return err == nil && strings.TrimSpace(typed) == name, err
}

// Question is a template question as the form needs it.
type Question struct {
	Name, Prompt, Help, Type string
	Choices                  []string
	Required                 bool
}

// Ask shows one question pre-filled with def and returns the raw answer:
// a select for choices, a confirm for bools, a validated input otherwise.
func Ask(q Question, def string) (string, error) {
	title := q.Prompt
	if title == "" {
		title = q.Name
	}
	switch q.Type {
	case "choice":
		v := def
		opts := make([]huh.Option[string], 0, len(q.Choices))
		for _, c := range q.Choices {
			opts = append(opts, huh.NewOption(c, c))
		}
		err := runForm(huh.NewSelect[string]().Title(title).Description(q.Help).Options(opts...).Value(&v))
		return v, err
	case "bool":
		v := def == "true" || def == "yes" || def == "y"
		err := runForm(huh.NewConfirm().Title(title).Description(q.Help).Value(&v))
		return strconv.FormatBool(v), err
	}
	v := def
	if q.Type == "list" {
		q.Help = strings.TrimSpace(q.Help + " (comma separated)")
	}
	err := runForm(huh.NewInput().Title(title).Description(q.Help).Value(&v).
		Validate(func(s string) error {
			s = strings.TrimSpace(s)
			if s == "" {
				if q.Required {
					return errors.New("an answer is required")
				}
				return nil
			}
			if q.Type == "int" {
				if _, err := strconv.Atoi(s); err != nil {
					return errors.New("an integer is expected")
				}
			}
			return nil
		}))
	return v, err
}

// Spin runs action behind a spinner titled title when stdout is a
// terminal, directly otherwise. The action must not print.
func Spin(title string, action func() error) error {
	if !Interactive || !isTerminal(os.Stderr) {
		return action()
	}
	var err error
	if serr := spinner.New().
		Title(" " + title).
		Output(os.Stderr).
		Action(func() { err = action() }).
		Run(); serr != nil {
		return serr
	}
	return err
}

// SpinCtx is Spin for actions taking a context.
func SpinCtx(ctx context.Context, title string, action func(context.Context) error) error {
	return Spin(title, func() error { return action(ctx) })
}
