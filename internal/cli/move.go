package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

const moveUsage = "move <task> <epic> [--relink] [--yes]"

func init() {
	register(Command{Name: "move", Usage: moveUsage,
		Summary: "move a task to another epic (notes, lists, screen group); --relink also moves its GitHub sub-issue",
		Run:     runMove})
}

// runMove: the upstream link changes only with --relink and a yes. Ported from cmd_move (dotfiles task/epic.sh).
func runMove(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var pos []string
	relink, yes := false, false
	for _, a := range args {
		switch a {
		case "--relink":
			relink = true
		case "--yes":
			yes = true
		default:
			pos = append(pos, a)
		}
	}
	if len(pos) != 2 {
		return e.usage("%s", moveUsage)
	}
	r, err := e.task(pos[0])
	if err != nil {
		return err
	}
	root := e.taskRoot(r)
	to, ok := e.st.EpicIn(root, pos[1]) // the task's own space first: two may share an epic's id
	if !ok {
		_, to, ok = e.st.Epic(pos[1])
	}
	if !ok {
		return fmt.Errorf("epic not found: %s (%s epic list)", pos[1], e.Prog)
	}
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return err
	}
	from := memory.FrontMatter(text, "epic")
	if from == to {
		e.info(r.ID + " is already in " + to)
		return nil
	}
	if err := e.setEpic(r, to); err != nil {
		return err
	}
	if err := e.writeTaskClaude(r); err != nil {
		return err
	}
	e.logTask(r, "moved from epic "+or(from, "none")+" to "+to)
	var oref string
	if from != "" {
		if t, err := store.ReadNote(e.epicNoteIn(root, from)); err == nil {
			oref = memory.FrontMatter(t, "ref")
			e.refreshEpicBlock(root, from)
		}
	}
	e.refreshEpicBlock(root, to)
	if msg := e.moveOnScreen(r, from, to); msg != "" {
		e.info(msg)
	}
	et, _ := store.ReadNote(e.epicNoteIn(root, to))
	nref, ticket := memory.FrontMatter(et, "ref"), memory.FrontMatter(text, "ticket")
	switch {
	case strings.Contains(ticket, "#") && strings.Contains(nref, "#"): // a GitHub sub-issue
		if relink && (yes || e.outwardAsk(fmt.Sprintf("move the sub-issue %s from %s to %s on GitHub?", ticket, or(oref, "none"), nref))) {
			if !strings.Contains(oref, "#") {
				oref = ""
			}
			issues, _ := lifeTrackers(e)
			if err := issues.MoveSubIssue(context.Background(), ticket, oref, nref); err != nil {
				return err
			}
			e.info(fmt.Sprintf("GitHub: %s is now a sub-issue of %s", ticket, nref))
		} else {
			e.info(fmt.Sprintf("GitHub link unchanged (%s under %s); --relink --yes moves the sub-issue", ticket, or(oref, "nothing")))
		}
	case tracker.IsWorkItem(ticket):
		e.info("Azure: the work item's parent is not changed by " + e.Prog + " (move it in Azure if the board should follow)")
	}
	e.info(fmt.Sprintf("%s moved: %s → %s", r.ID, or(from, "none"), to))
	return nil
}
