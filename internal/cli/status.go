package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/herdr"
	"github.com/KeveenMenezes/baton/internal/mux/none"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "status", Usage: "status [epic] [--all] [--json] [--pr]",
		Summary: "the tasks by epic: cycle, agents, Next step, PRs (--all: done too)", Run: runStatus})
	register(Command{Name: "list", Usage: "list [--all] [--json]",
		Summary: "the active tasks (--all: every task) and their agents", Run: runList})
}

// muxOf is the multiplexer status and list read (herdr unless BATON_MUX=none).
func (e *env) muxOf() mux.Mux {
	if e.Mux == "none" {
		return none.Mux{W: io.Discard}
	}
	return herdr.New(e.Herdr)
}

func (e *env) snapshotMux() mux.Snapshot {
	s, _ := e.muxOf().Snapshot(context.Background()) // what was read; a missing herdr is an empty screen
	return s
}

func (e *env) space(i int) string {
	if i < len(e.Spaces) {
		return e.Spaces[i]
	}
	return ""
}

// boardTask reads what status and list need of one task.
func (e *env) boardTask(i int, r store.Ref, text string, prs bool) board.Task {
	t := board.Task{
		ID: r.ID, Space: e.space(i), Dir: r.Dir,
		FM:    func(k string) string { return memory.FrontMatter(text, k) },
		Next:  memory.SectionFirstLine(text, "Next step"),
		Repos: store.Repos(r.Dir), Accept: e.st.AcceptCount(r.Dir),
	}
	if st, err := e.st.State(r.Dir); err == nil {
		t.State = cycle.NormalizeState(st)
	}
	// idle: since the last write of TASK.md or of any role's transcript. Ported from task_idle_s (task/layout.sh).
	newest := store.MTime(note(r))
	for _, role := range []string{"implementer", "tester", "reviewer"} {
		if f := store.SessionFile(e.ClaudeDirs, t.FM("session_"+role)); f != "" {
			if m := store.MTime(f); m > newest {
				newest = m
			}
		}
	}
	t.IdleS = host.Now().Unix() - newest
	if prs {
		for _, n := range t.Repos {
			t.Worktrees = append(t.Worktrees, filepath.Join(r.Dir, n))
		}
	}
	return t
}

// tasksOf lists the tasks of every root (only root `only` when >= 0) whose status keep accepts.
func (e *env) tasksOf(only int, keep func(text string) bool, prs bool) []board.Task {
	var out []board.Task
	for i, root := range e.st.Roots {
		if only >= 0 && i != only {
			continue
		}
		for _, r := range (&store.Store{Roots: []string{root}}).Tasks() {
			if strings.HasPrefix(r.ID, ".") {
				continue // the bash glob skips hidden folders
			}
			text, err := store.ReadNote(note(r))
			if err != nil || !keep(text) {
				continue
			}
			out = append(out, e.boardTask(i, r, text, prs))
		}
	}
	return out
}

// runList is `list`. Ported from cmd_list (dotfiles bin/task).
func runList(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	all, json := false, false
	for _, a := range args {
		switch a {
		case "--all":
			all = true
		case "--json":
			json = true
		}
	}
	snap := e.snapshotMux()
	tasks := e.tasksOf(-1, func(text string) bool {
		s := memory.FrontMatter(text, "status")
		return all || s == "active" || s == "ativa"
	}, false)
	rows := board.List(tasks, snap)
	if json {
		s, err := board.JSON(rows)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, s)
		return err
	}
	_, err = io.WriteString(out, board.ListText(rows))
	return err
}

// runStatus is `status`. Ported from cmd_status (dotfiles task/epic.sh).
func runStatus(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var want string
	pr, json, all := false, false, false
	for _, a := range args {
		switch a {
		case "--pr":
			pr = true
		case "--json":
			json = true
		case "--all":
			all = true
		default:
			want = a
		}
	}
	only := -1
	if want != "" {
		i, id, ok := e.st.Epic(want)
		if !ok {
			return fmt.Errorf("epic not found: %s (%s epic list)", want, e.Prog)
		}
		only, want = i, id
	}
	snap := e.snapshotMux()
	tasks := e.tasksOf(only, func(text string) bool {
		switch board.Active(memory.FrontMatter(text, "status")) {
		case "active":
		case "done":
			if !all {
				return false
			}
		default:
			return false
		}
		return want == "" || memory.FrontMatter(text, "epic") == want
	}, pr)
	rows := board.Status(tasks, snap)
	if len(rows) == 0 {
		if json {
			_, err = fmt.Fprintln(out, "[]")
		}
		return err
	}
	if pr {
		return e.statusPR(rows, json)
	}
	if json {
		s, err := board.JSON(rows)
		if err != nil {
			return err
		}
		_, err = io.WriteString(out, s)
		return err
	}
	for _, g := range board.Group(rows) {
		fmt.Fprintln(out, board.Header(g))
		for _, r := range g {
			for _, l := range r.Lines() {
				fmt.Fprintln(out, l)
			}
		}
	}
	return nil
}

// statusPR is status --pr: the PR lines come from the tracker (step 3 of Fase 2b; until then the bash task
// keeps --pr).
func (e *env) statusPR(_ []board.StatusRow, _ bool) error {
	return fmt.Errorf("status --pr: not in baton yet")
}
