// Package cli is the command line: parsing, help and output. Each command lives in its own file and registers
// itself in init(); commands call the core packages and never shell out or touch files directly.
package cli

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Command is one subcommand.
type Command struct {
	Name    string
	Usage   string // one line, shown by help
	Summary string
	Run     func(args []string, out, errw io.Writer) error
}

var commands = map[string]Command{}

func register(c Command) {
	if _, dup := commands[c.Name]; dup {
		panic("cli: duplicate command " + c.Name)
	}
	commands[c.Name] = c
}

// Run dispatches args to a command and returns the process exit code.
func Run(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		help(out)
		return 0
	}
	c, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(errw, "baton: unknown command %q (baton help)\n", args[0])
		return 2
	}
	if err := c.Run(args[1:], out, errw); err != nil {
		var code exitCode
		if errors.As(err, &code) {
			return int(code)
		}
		fmt.Fprintf(errw, "%s: %v\n", prog(), err)
		return 1
	}
	return 0
}

func help(out io.Writer) {
	names := make([]string, 0, len(commands))
	for n := range commands {
		if !strings.HasPrefix(n, "__") { // hidden: for the bash task and the tests
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fmt.Fprintln(out, "baton: epics and tasks with AI role agents (build → check → ship)\n\nCommands:")
	for _, n := range names {
		c := commands[n]
		u := strings.TrimSpace(c.Usage)
		if len(u) > 34 { // a long usage gets its own line
			fmt.Fprintf(out, "  %s\n  %-34s %s\n", u, "", c.Summary)
			continue
		}
		fmt.Fprintf(out, "  %-34s %s\n", u, c.Summary)
	}
}
