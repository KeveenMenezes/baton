// Package cli is the command line: parsing, help and output. Each command lives in its own file and registers
// itself in init(); commands call the core packages and never shell out or touch files directly.
package cli

import (
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
)

// Command is one subcommand.
type Command struct {
	Name    string
	Usage   string // one line, shown by help
	Summary string
	Hidden  bool // another name of a command, left out of help; it runs all the same
	Run     func(args []string, out, errw io.Writer) error
}

var commands = map[string]Command{}

func register(c Command) {
	if _, dup := commands[c.Name]; dup {
		panic("cli: duplicate command " + c.Name)
	}
	commands[c.Name] = c
}

// dispatch runs the command args name and returns the process exit code.
func dispatch(args []string, out, errw io.Writer) int {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		help(out)
		return 0
	}
	args = resolveLegacy(args)
	c, ok := commands[args[0]]
	if why, gone := retired[args[0]]; !ok && gone {
		fmt.Fprintf(errw, "%s: %s is retired: %s\n", prog(), args[0], why)
		return 2
	}
	if !ok {
		fmt.Fprintf(errw, "%[1]s: unknown command %[2]q (%[1]s help)\n", prog(), args[0])
		return 2
	}
	if err := c.Run(args[1:], out, errw); err != nil {
		var code exitCode
		if errors.As(err, &code) {
			return int(code)
		}
		fmt.Fprintf(errw, "%s: %s\n", prog(), cycle.Named(err.Error(), prog()))
		return 1
	}
	return 0
}

// helpGroups are the blocks of help, in order: what the user runs, what the agents run, maintenance. A command not
// named in agentCmds or upkeepCmds is the user's.
var helpGroups = []string{"You", "Agents", "Maintenance"}

var (
	agentCmds  = set("accept", "finding", "ready", "log", "next", "map", "summary", "preflight", "bg", "run-tab", "hook", "handoff")
	upkeepCmds = set("config", "doctor", "lint", "rotate", "step", "tracker", "version", "watch", "visual")
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func helpGroup(name string) string {
	switch {
	case agentCmds[name]:
		return "Agents"
	case upkeepCmds[name]:
		return "Maintenance"
	}
	return "You"
}

// help lists the commands in three blocks (you / agents / maintenance). Every command line starts with two spaces
// and its name (scripts grep it so).
func help(out io.Writer) {
	names := make([]string, 0, len(commands))
	for n, c := range commands {
		if !c.Hidden && !strings.HasPrefix(n, "__") { // hidden: for the screens, the hooks and the tests
			names = append(names, n)
		}
	}
	sort.Strings(names)
	fmt.Fprintln(out, "baton: epics and tasks with AI role agents (build → check → ship)")
	for _, g := range helpGroups {
		fmt.Fprintf(out, "\n%s:\n", g)
		for _, n := range names {
			if helpGroup(n) != g {
				continue
			}
			c := commands[n]
			u := strings.TrimSpace(c.Usage)
			if len(u) > 34 { // a long usage gets its own line
				fmt.Fprintf(out, "  %s\n  %-34s %s\n", u, "", c.Summary)
				continue
			}
			fmt.Fprintf(out, "  %-34s %s\n", u, c.Summary)
		}
	}
}
