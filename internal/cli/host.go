package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// Host is what commands take from the process besides their arguments and out/err: the environment, the working
// folder, the clock, stdin and the terminal. This file is the only one in the package that touches the process;
// tests swap host for a fake.
type Host struct {
	Getenv func(string) string
	Getwd  func() (string, error)
	Now    func() time.Time
	Stdin  io.Reader
	// Ask puts a y/N question on the terminal; without one the answer is yes (the caller has already warned).
	// Ported from cycle_ask (dotfiles task/cycle.sh).
	Ask func(question string, errw io.Writer) bool
	// Tty says whether stdin is a terminal (the bash `-t 0`): a question is asked only then (nil: never).
	Tty func() bool
	// Cols is the width of the terminal on stdout (0 when stdout is not one).
	Cols func() int
	// Environ is the environment the adapters' tools run with (gh, az).
	Environ func() []string
	// Mux replaces the multiplexer the environment names (tests: an in-memory one); nil in main.
	Mux mux.Mux
	// Preflight replaces the preflight checks of a task (tests); nil in main.
	Preflight func(id string) []string
}

var host = Host{Getenv: os.Getenv, Getwd: os.Getwd, Now: time.Now, Stdin: os.Stdin, Ask: ttyAsk, Cols: ttyCols,
	Tty: func() bool { return isTerminal(os.Stdin) }, Environ: os.Environ}

func ttyCols() int {
	w, _, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		return 0
	}
	return w
}

// isTerminal says whether f is a terminal (isatty, as the bash `-t 0`): /dev/null is a character device but not one.
func isTerminal(f *os.File) bool { return term.IsTerminal(int(f.Fd())) }

func ttyAsk(q string, errw io.Writer) bool {
	if !isTerminal(os.Stdin) {
		return true
	}
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return true
	}
	defer func() { _ = tty.Close() }()
	fmt.Fprintf(errw, "%s [y/N] ", q)
	a, err := bufio.NewReader(tty).ReadString('\n')
	if err != nil && a == "" {
		return false
	}
	a = strings.TrimRight(a, "\r\n")
	return a == "y" || a == "Y"
}
