package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
)

const closeUsage = "close <id|.> [--yes] [--keep-screen]"

func init() {
	register(Command{Name: "close", Usage: closeUsage,
		Summary: "close a task: its worktrees go (only clean ones; the branches stay), the stage becomes done, its screen closes",
		Run:     runClose})
	closeTask = func(e *env, r store.Ref, yes bool) error { return e.closeRef(r, yes, false) }
}

// closeRow is one line of close's table: a repository of the task, its branch, its changes and its PR.
type closeRow struct {
	Repo, Branch string
	Link         bool // a link to a worktree elsewhere (the main clone's): never removed, never checked
	Dirty        int
	PR           string // MERGED, OPEN, CLOSED or "" (no PR)
}

// closeRows checks each repository of the task. Ported from cmd_close (dotfiles bin/task).
func (e *env) closeRows(ctx context.Context, r store.Ref) ([]closeRow, error) {
	v := lifeVCS(e)
	issues, _ := lifeTrackers(e)
	var rows []closeRow
	for _, n := range store.Repos(r.Dir) {
		p := filepath.Join(r.Dir, n)
		if store.IsLink(p) {
			rows = append(rows, closeRow{Repo: n, Link: true})
			continue
		}
		d, err := v.Dirty(p)
		if err != nil {
			return nil, err
		}
		rows = append(rows, closeRow{Repo: n, Branch: v.Branch(p), Dirty: d, PR: issues.PRState(ctx, p)})
	}
	return rows, nil
}

// printCloseRows prints the table and counts what blocks (changes) and what is only warned about (no merged PR).
func printCloseRows(w io.Writer, rows []closeRow) (blockers, unmerged int) {
	line := func(a, b, c, d string) { fmt.Fprintf(w, "%-34s %-48s %-7s %s\n", a, b, c, d) }
	line("REPO", "BRANCH", "CLEAN", "MERGED")
	for _, x := range rows {
		if x.Link {
			line(x.Repo, "(link to the main clone)", "-", "-")
			continue
		}
		clean, merged := "yes", "no"
		if x.Dirty > 0 {
			clean = fmt.Sprintf("no(%d)", x.Dirty)
			blockers++
		}
		if x.PR == "MERGED" {
			merged = "yes"
		} else {
			unmerged++
		}
		if x.PR != "" {
			merged += " (" + x.PR + ")"
		}
		line(x.Repo, x.Branch, clean, merged)
	}
	return blockers, unmerged
}

// runClose closes a task: only clean worktrees go (the branches stay), never while one of its agents works; the
// note stays with the stage done (discarded stays discarded) and the closed date; the screen goes last.
// "." (the task of this folder) is the user's own command (the task's settings deny `close` to its agents): it asks
// nothing. Ported from cmd_close (dotfiles bin/task).
func runClose(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var id string
	yes, keep := false, false
	for _, a := range args {
		switch {
		case a == "--yes" || a == "-y":
			yes = true
		case a == "--keep-screen":
			keep = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown option: %s (%s %s)", a, e.Prog, closeUsage)
		case id != "":
			return e.usage("%s", closeUsage)
		default:
			id = a
		}
	}
	if id == "" {
		return e.usage("%s", closeUsage)
	}
	if id == "." {
		yes = true
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	return e.closeRef(r, yes, keep)
}

// closeRef closes the task r: the checks, the confirmation (unless yes), the worktrees, the stage, the screen last
// (unless keep). The cycle's exit effect calls it too (closeTask).
func (e *env) closeRef(r store.Ref, yes, keep bool) error {
	ctx := context.Background()
	rows, err := e.closeRows(ctx, r)
	if err != nil {
		return err
	}
	blockers, unmerged := printCloseRows(e.out, rows)
	if blockers > 0 {
		return fmt.Errorf("some worktrees have pending changes; commit or discard them before closing")
	}
	if unmerged > 0 {
		e.warn(fmt.Sprintf("%d branch(es) without a merged PR; the code stays in the branches, only the worktrees go away", unmerged))
	}
	// the pane running this (an agent of the task closing its own task, through the user's "!") never blocks
	self := selfPane()
	if busy := e.busyOnScreen(r, true, self); len(busy) > 0 {
		for k, b := range busy {
			busy[k] = strings.TrimPrefix(b, "agent: ")
		}
		return fmt.Errorf("an agent of this task is working or blocked (%s); never closed", strings.Join(busy, ";"))
	}
	label := board.Label(r.ID)
	if keep {
		fmt.Fprintf(e.out, "\nRemoves the worktrees above (the branches stay); %q stays on screen with its agents. The note stays.\n", label)
	} else {
		fmt.Fprintf(e.out, "\nRemoves the worktrees above (the branches stay) and closes %q on screen (tab or workspace), "+
			"ending its role agents (their sessions stay resumable). The note stays.\n", label)
	}
	if !yes {
		a, ok := life.Line("Close "+r.ID+"? [y/N] ", e.errw) // from stdin, as the bash read: a pipe answers too
		if !ok || !yesAnswer(a) {
			return fmt.Errorf("cancelled (no terminal? %s close %s --yes, or %s close . from the task folder)", e.Prog, r.ID, e.Prog)
		}
	}
	// the screen goes last: closing it ends the agents, maybe the one running this
	places := e.placesOnScreen(r)
	names := store.Repos(r.Dir)
	if err := e.st.EditNote(r.Note, func(t string) string { return memory.AddToList(t, "repos", false, names...) }); err != nil {
		return err
	}
	v := lifeVCS(e)
	failed := 0
	for _, n := range names {
		p := filepath.Join(r.Dir, n)
		if store.IsLink(p) {
			if err := store.Unlink(p); err != nil {
				e.warn(err.Error())
				failed++
			}
			continue
		}
		if err := v.RemoveWorktree(v.MainOf(p), p); err != nil {
			e.warn(err.Error())
			failed++
			continue
		}
		e.info("removed: " + n)
	}
	if failed > 0 {
		return fmt.Errorf("%d worktree(s) not removed; the task stays open (fix them and run %s close again)", failed, e.Prog)
	}
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return err
	}
	edit := func(t string) string { return memory.SetFrontMatter(t, "status", "closed") }
	if memory.HasFrontMatterBlock(text) {
		st, _ := e.st.State(r.NoteDir)
		stage := "done"
		if memory.TaskStage(text, string(st.Stage)) == "discarded" {
			stage = "discarded"
		}
		edit = func(t string) string { return memory.SetTaskStage(t, stage) }
	}
	day := host.Now().Format("2006-01-02")
	if err := e.st.EditNote(r.Note, func(t string) string { return memory.SetFrontMatter(edit(t), "closed", day) }); err != nil {
		return err
	}
	e.logTask(r, "task closed")
	ep := memory.FrontMatter(text, "epic")
	root := e.taskRoot(r)
	e.refreshEpicBlock(root, ep)
	e.wipOnScreen(e.epicIn(root, ep))
	e.info("task closed: " + r.ID)
	if !keep {
		e.closeOnScreen(places, self)
	}
	return nil
}

// yesAnswer: y or s (sim), as the bash [[ $answer =~ ^[yYsS] ]].
func yesAnswer(a string) bool {
	a = strings.TrimSpace(a)
	return a != "" && strings.ContainsAny(a[:1], "yYsS")
}
