package scaffold

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Prompter asks questions on a terminal.
type Prompter struct {
	in  *bufio.Reader
	out io.Writer
}

// NewPrompter returns a Prompter reading in and writing questions to out.
func NewPrompter(in io.Reader, out io.Writer) *Prompter {
	return &Prompter{in: bufio.NewReader(in), out: out}
}

// Ask implements Asker.
func (p *Prompter) Ask(q Question, def string) (string, error) {
	label := q.Prompt
	if label == "" {
		label = q.Name
	}
	if q.Help != "" {
		fmt.Fprintf(p.out, "  # %s\n", q.Help)
	}
	switch q.Type {
	case "choice":
		for i, c := range q.Choices {
			fmt.Fprintf(p.out, "  %d) %s\n", i+1, c)
		}
	case "list":
		label += " (comma separated)"
	case "bool":
		if def == "" {
			def = "false"
		}
		label += " (y/n)"
	}
	if def != "" {
		fmt.Fprintf(p.out, "? %s [%s]: ", label, def)
	} else {
		fmt.Fprintf(p.out, "? %s: ", label)
	}
	line, err := p.in.ReadString('\n')
	if err != nil && (err != io.EOF || line == "") {
		if err == io.EOF {
			fmt.Fprintln(p.out)
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// IsTerminal reports whether f is a character device (an interactive tty).
func IsTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
