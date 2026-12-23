package cli

import (
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

func init() {
	register(Command{Name: "tickets", Usage: "tickets",
		Summary: "the tickets of the active tasks, one per line (owner/repo#n, AB#id): gh-dash marks the rows that have a task",
		Run:     runTickets})
}

var workIDRx = regexp.MustCompile(`^([0-9]+)-`)

// runTickets reads only the front matter: no screen, no network (gh-dash runs it on every start).
// Ported from cmd_tickets (dotfiles bin/task).
func runTickets(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if _, err := e.parse("tickets", args, 0, nil); err != nil {
		return err
	}
	for i := range e.st.Roots {
		work := e.space(i) == "work"
		for _, r := range e.tasksIn(i) {
			text, err := store.ReadNote(r.Note)
			if err != nil || !memory.OpenTask(text) {
				continue
			}
			if t := ticketLine(work, r.ID, memory.FrontMatter(text, "ticket")); t != "" {
				fmt.Fprintln(e.out, t)
			}
		}
	}
	return nil
}

// ticketLine: an issue as it is; in the work space a numeric ticket or an id that starts with one is a work item.
func ticketLine(work bool, id, ticket string) string {
	switch {
	case strings.Contains(ticket, "#"):
		return ticket
	case work && tracker.IsWorkItem(ticket):
		return "AB#" + ticket
	case work:
		if m := workIDRx.FindStringSubmatch(id); m != nil {
			return "AB#" + m[1]
		}
	}
	return ""
}
