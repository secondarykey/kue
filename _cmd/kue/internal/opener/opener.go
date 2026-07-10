// Package opener launches an external program to open a file, defaulting to
// the OS's own "open this file" command. It has no Wails dependency, per the
// "Wails stays in _cmd/" convention.
package opener

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

// Open launches command (or the OS default, if command is empty) with
// fullPath appended as its last argument. It only starts the process — it
// doesn't wait for it to exit, since e.g. Windows' explorer can return a
// non-zero exit code even on success, so an exit code isn't a reliable
// success signal here.
func Open(fullPath, command string) error {
	args := splitCommand(command)
	var prog string
	if len(args) == 0 {
		prog = defaultCommand(runtime.GOOS)
	} else {
		prog = args[0]
		args = args[1:]
	}
	args = append(args, fullPath)

	if err := exec.Command(prog, args...).Start(); err != nil {
		return fmt.Errorf("opener: failed to start %q: %w", prog, err)
	}
	return nil
}

// defaultCommand returns the platform's default "open this file" program.
func defaultCommand(goos string) string {
	switch goos {
	case "windows":
		return "explorer"
	case "darwin":
		return "open"
	default:
		return "xdg-open"
	}
}

// splitCommand splits a user-provided command string into a program plus
// arguments, on whitespace, with double-quote support so a quoted program
// path (or argument) can contain spaces of its own, e.g.
// `"C:\Program Files\VSCode\Code.exe" -g` splits into
// ["C:\Program Files\VSCode\Code.exe", "-g"]. Quote characters themselves are
// stripped; whitespace inside a quoted span is preserved. No escape sequence
// support (e.g. `\"`) is needed for this use case. Returns nil for an empty
// or whitespace-only string.
func splitCommand(s string) []string {
	var fields []string
	var cur strings.Builder
	inQuotes := false
	hasCur := false

	flush := func() {
		if hasCur {
			fields = append(fields, cur.String())
			cur.Reset()
			hasCur = false
		}
	}

	for _, r := range s {
		switch {
		case r == '"':
			inQuotes = !inQuotes
			hasCur = true
		case !inQuotes && (r == ' ' || r == '\t'):
			flush()
		default:
			cur.WriteRune(r)
			hasCur = true
		}
	}
	flush()

	return fields
}
