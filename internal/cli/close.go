package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

const closeUsage = "close <id|.> [--yes] [--keep-screen]"

func init() {
	register(Command{Name: "close", Usage: closeUsage,
		Summary: "close a task: its worktrees go (only clean ones; the branches stay), the stage becomes done, its screen closes",
		Run:     runClose})
}

// closeRow is one line of close's table: a repository of the task, its branch, its changes and its PR.
type closeRow struct {
	Repo, Branch string
	Link         bool // a link to a worktree elsewhere (the main clone's): never removed, never checked
	Dirty        int
	PR           string // MERGED, OPEN, CLOSED or "" (no PR)
	Merged       bool   // every commit is in the merged PR or in origin's default branch (a merge without a PR)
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
		pr, head := issues.PRState(ctx, p)
		x := closeRow{Repo: n, Branch: v.Branch(p), Dirty: d, PR: pr}
		if pr != "MERGED" {
			head = ""
		}
		x.Merged = (pr == "MERGED" || pr == "") && v.Merged(p, head)
		rows = append(rows, x)
	}
	return rows, nil
}

// closeCounts is how many worktrees block the close (changes) and how many are only asked about (not merged).
func closeCounts(rows []closeRow) (dirty, unmerged int) {
	for _, x := range rows {
		if x.Dirty > 0 {
			dirty++
		}
		if !x.Link && !x.Merged {
			unmerged++
		}
	}
	return dirty, unmerged
}

// printCloseRows prints the table.
func printCloseRows(w io.Writer, rows []closeRow) {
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
		}
		if x.Merged {
			merged = "yes"
		}
		if x.PR != "" {
			merged += " (" + x.PR + ")"
		}
		line(x.Repo, x.Branch, clean, merged)
	}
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
	yes, keep := false, false
	rest, err := e.parse(closeUsage, args, 1, opts{"--yes": &yes, "--keep-screen": &keep})
	if err != nil {
		return err
	}
	id := value(rest, 0)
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

// closeRef closes the task r: the checks, the confirmation (only with an unmerged branch, unless yes), the worktrees, the stage, the screen last
// (unless keep).
func (e *env) closeRef(r store.Ref, yes, keep bool) error {
	ctx := context.Background()
	rows, err := e.closeRows(ctx, r)
	if err != nil {
		return err
	}
	printCloseRows(e.out, rows)
	dirty, unmerged := closeCounts(rows)
	if dirty > 0 {
		return fmt.Errorf("some worktrees have pending changes; commit or discard them before closing")
	}
	if unmerged > 0 {
		e.warn(fmt.Sprintf("%d branch(es) not merged; the code stays in the branches, only the worktrees go away", unmerged))
	}
	// the pane running this (an agent of the task closing its own task, through the user's "!") never blocks
	// and a multiplexer that is not running has no agent on screen: the user's own close trusts that, the automatic
	// one (closeFinished) does not, since the watch may look at another server than the user's
	if busy, err := e.busyAgents(r); err != nil && !errors.Is(err, mux.ErrNotRunning) {
		return fmt.Errorf("cannot tell whether an agent of this task works, so it is not closed: %s (nothing on screen? BATON_MUX=none %s close %s)",
			firstLine(err.Error()), e.Prog, r.ID)
	} else if busy != "" {
		return fmt.Errorf("an agent of this task is working or blocked (%s); never closed", busy)
	}
	label := board.Label(r.ID)
	if keep {
		fmt.Fprintf(e.out, "\nRemoves the worktrees above (the branches stay); %q stays on screen with its agents. The note stays.\n", label)
	} else {
		fmt.Fprintf(e.out, "\nRemoves the worktrees above (the branches stay) and closes %q on screen (tab or workspace), "+
			"ending its role agents (their sessions stay resumable). The note stays.\n", label)
	}
	// a merged and clean task closes at once: nothing in it can be lost
	if unmerged > 0 && !yes && !host.Ask("Close "+r.ID+"?", e.errw) {
		return fmt.Errorf("cancelled (no terminal? %s close %s --yes, or %s close . from the task folder)", e.Prog, r.ID, e.Prog)
	}
	return e.closeNow(r, keep)
}

// busyAgents is the task's agents that work or are blocked, but the one running this ("" when none).
func (e *env) busyAgents(r store.Ref) (string, error) {
	busy, err := e.busyOnScreen(r, true, selfPane())
	if err != nil {
		return "", err
	}
	for k, b := range busy {
		busy[k] = strings.TrimPrefix(b, "agent: ")
	}
	return strings.Join(busy, ";"), nil
}

// closeFinished closes a task that was just moved to done or discarded: with clean worktrees, idle agents and merged
// code nothing can be lost, so nothing is asked. ask: unmerged code is asked about, once. why says what kept the
// task open ("" when it closed).
func (e *env) closeFinished(r store.Ref, ask bool) (why string) {
	if host.Getenv("CLAUDE_CODE_SESSION_ID") != "" || host.Getenv("BATON_AGENT") != "" {
		return "an agent's command never closes a task (x in the hub does)"
	}
	rows, err := e.closeRows(context.Background(), r)
	if err != nil {
		return err.Error()
	}
	dirty, unmerged := closeCounts(rows)
	if dirty > 0 {
		return fmt.Sprintf("%d worktree(s) with pending changes", dirty)
	}
	why = fmt.Sprintf("%d branch(es) not merged", unmerged)
	if unmerged > 0 && !ask {
		return why
	}
	if busy, err := e.busyAgents(r); err != nil {
		return "cannot tell whether an agent works (" + firstLine(err.Error()) + ")"
	} else if busy != "" {
		return "an agent works or is blocked (" + busy + ")"
	}
	if unmerged > 0 {
		printCloseRows(e.errw, rows)
		if !host.Ask("Not merged; the code stays in the branches. Close "+r.ID+"?", e.errw) {
			return why
		}
	}
	if err := e.closeNow(r, false); err != nil {
		return err.Error()
	}
	return ""
}

// closeNow removes the worktrees, closes the note and, last, the screen (unless keep). The checks are the caller's.
func (e *env) closeNow(r store.Ref, keep bool) error {
	self := selfPane()
	store.ClearUndo(r.NoteDir) // a move from before the close is not undone after it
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
	if err := store.Unmark(r.NoteDir, closePending); err != nil {
		e.warn(err.Error())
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
