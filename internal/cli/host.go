package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"golang.org/x/term"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/tui"
)

// Host is what commands take from the process besides their arguments and out/err: the environment, the working
// folder, the clock, stdin and the terminal. This file is the only one in the package that touches the process;
// tests swap host for a fake.
type Host struct {
	Getenv func(string) string
	// Unsetenv drops a variable from the process, so what a command starts does not inherit it (nil in the tests).
	Unsetenv func(string)
	Getwd    func() (string, error)
	Now      func() time.Time
	Stdin    io.Reader
	// Ask is the one yes/no question of every command: a single key on a terminal, a line from a pipe, and no
	// when nothing answers.
	Ask func(question string, errw io.Writer) bool
	// Cols is the width of the terminal on stdout (0 when stdout is not one).
	Cols func() int
	// Environ is the environment the adapters' tools run with (gh, az).
	Environ func() []string
	// Mux replaces the multiplexer the environment names (tests: an in-memory one); nil in main.
	Mux mux.Mux
	// Preflight replaces the preflight checks of a task (tests); nil in main.
	Preflight func(id string) []string
	// Screen runs a full-screen model on the terminal until it quits (tests: drive it with messages).
	Screen func(m tea.Model) (tea.Model, error)
	// Append adds a line to a file (BOARD_TRACE); Touch sets a stamp's time, creating it.
	Append func(path, line string)
	Touch  func(path string, at time.Time)
	// Self is this binary, which a screen's action and a panel's pane run (nil: baton in PATH; the tests set a
	// script, never the test binary).
	Self func() (string, error)
}

var host = Host{Getenv: os.Getenv, Unsetenv: func(k string) { _ = os.Unsetenv(k) }, Getwd: os.Getwd, Now: time.Now, Stdin: os.Stdin, Ask: ask, Cols: ttyCols,
	Environ: os.Environ, Screen: ttyScreen, Append: appendLine, Touch: touch,
	Self: os.Executable}

// errNoTerminal: a live screen started without a terminal (an agent's shell, a pipe).
var errNoTerminal = errors.New("needs a terminal")

// ttyScreen runs m on the terminal (/dev/tty), as the bash screens read their keys from it.
func ttyScreen(m tea.Model) (tea.Model, error) {
	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil, errNoTerminal
	}
	defer func() { _ = tty.Close() }()
	return tui.Program(m, tty, os.Stdout).Run()
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}

func touch(path string, at time.Time) {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_ = f.Close()
	}
	_ = os.Chtimes(path, at, at)
}

func ttyCols() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return 0
	}
	return w
}

// isTerminal says whether f is a terminal (isatty, as the bash `-t 0`): /dev/null is a character device but not one.
func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

// ask puts a [y/N] question on stdin: one key, no Enter, on a terminal; a line from a pipe. No answer is a no.
func ask(q string, errw io.Writer) bool {
	fmt.Fprintf(errw, "%s [y/N] ", q)
	if !isTerminal(os.Stdin) {
		a, _ := stdin.ReadString('\n')
		fmt.Fprintln(errw)
		return saidYes(a)
	}
	fd := int(os.Stdin.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return false
	}
	k, err := stdin.ReadByte()
	_ = term.Restore(fd, old)
	if err != nil || k < ' ' { // Esc, Enter, ctrl-c
		k = 'n'
	}
	fmt.Fprintf(errw, "%c\n", k)
	return saidYes(string(rune(k)))
}

// saidYes: y, s, yes or sim, in any case.
func saidYes(a string) bool {
	switch strings.ToLower(strings.TrimSpace(a)) {
	case "y", "s", "yes", "sim":
		return true
	}
	return false
}
