package scaffold

import "os"

// IsTerminal reports whether f is a character device (an interactive tty).
func IsTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
