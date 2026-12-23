package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/desktop"
	"github.com/KeveenMenezes/baton/internal/mux/herdr"
	"github.com/KeveenMenezes/baton/internal/mux/none"
	"github.com/KeveenMenezes/baton/internal/mux/tmux"
	"github.com/KeveenMenezes/baton/internal/store"
)

func init() {
	register(Command{Name: "status", Usage: "status [epic] [--all] [--json] [--pr]",
		Summary: "the tasks by epic: cycle, agents, Next step, PRs (--all: done too)", Run: runStatus})
	register(Command{Name: "list", Hidden: true, Usage: "list [--all] [--json]",
		Summary: "the active tasks (--all: every task) and their agents", Run: runList})
}

// muxOf is the multiplexer of the config (mux: herdr, tmux or none). none prints to w what the user runs by hand;
// tmux and none read the agents from the registry the hooks fill (ADR 0009).
func (e *env) muxOf(w io.Writer) mux.Mux {
	if host.Mux != nil {
		return host.Mux
	}
	switch e.Mux {
	case "none":
		return none.Mux{W: w, Agents: e.agents, Notifier: desktop.Notifier(runtime.GOOS)}
	case "tmux":
		m := tmux.New("", e.TmuxSocket)
		reg := e.registry()
		m.Agents, m.Notifier = e.agents, desktop.Notifier(runtime.GOOS)
		m.Forget = func(session string) { _ = reg.Forget(session) }
		return m
	}
	m := herdr.New(e.Herdr)
	m.Grouped, m.Socket = e.HerdrGroups, e.HerdrSocket
	return m
}

func (e *env) registry() agentstate.Registry {
	return agentstate.Registry{Dir: agentstate.Dir(host.Getenv)}
}

// agents are the registry's agents, newest first, whatever their age: an agent may wait on the user for days. tmux
// checks each against its pane; a session that ended without its SessionEnd hook leaves at the next SessionStart
// (Prune: its tmux server gone, or a week old elsewhere).
func (e *env) agents() []agentstate.Entry {
	es, _ := e.registry().List() // an unreadable registry: no agent known
	return es
}

func (e *env) snapshotMux() mux.Snapshot {
	s, _ := e.muxOf(io.Discard).Snapshot(context.Background()) // what was read; a missing herdr is an empty screen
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
		FM: func(k string) string {
			if k == "status" { // derived from the stage (ADR 0008); an older note's own status as it is
				return memory.TaskStatus(text)
			}
			return memory.FrontMatter(text, k)
		},
		Next:  memory.SectionFirstLine(text, "Next step"),
		Repos: store.Repos(r.Dir), Accept: e.st.AcceptCount(r.NoteDir),
	}
	if st, err := e.st.State(r.NoteDir); err == nil {
		t.State = cycle.NormalizeState(st)
		t.Merged = t.State.Stage == model.StageShip && e.mergedPRs(r.NoteDir, t.State)
	}
	t.NotClosed = notClosed(r, text)
	// idle: since the last write of the note or of any role's transcript. Ported from task_idle_s (task/layout.sh).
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

// notClosed reports whether a finished task still has its worktrees: only the close removes them.
func notClosed(r store.Ref, text string) bool {
	return board.Active(memory.TaskStatus(text)) == "done" && memory.FrontMatter(text, "closed") == "" && len(store.Repos(r.Dir)) > 0
}

// tasksOf lists the tasks of every root (only root `only` when >= 0) whose status keep accepts.
func (e *env) tasksOf(only int, keep func(r store.Ref, text string) bool, prs bool) []board.Task {
	var out []board.Task
	for i, root := range e.st.Roots {
		if only >= 0 && i != only {
			continue
		}
		for _, r := range store.New([]string{root}, e.st.Vault(i)).Tasks() {
			if strings.HasPrefix(r.ID, ".") {
				continue // the bash glob skips hidden folders
			}
			text, err := store.ReadNote(note(r))
			if err != nil || !keep(r, text) {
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
	if _, err := e.parse("list [--all] [--json]", args, 0, opts{"--all": &all, "--json": &json}); err != nil {
		return err
	}
	snap := e.snapshotMux()
	tasks := e.tasksOf(-1, func(_ store.Ref, text string) bool {
		return all || memory.OpenTask(text)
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

// statusRows are the rows of `status [epic] [--all]` (with prs, the worktrees the PR lines are looked up in) and
// the epic's id ("" for every epic).
func (e *env) statusRows(want string, all, prs bool) ([]board.StatusRow, string, error) {
	only := -1
	if want != "" {
		i, id, ok := e.st.Epic(want)
		if !ok {
			return nil, "", fmt.Errorf("epic not found: %s (%s epic list)", want, e.Prog)
		}
		only, want = i, id
	}
	snap := e.snapshotMux()
	tasks := e.tasksOf(only, func(r store.Ref, text string) bool {
		switch board.Active(memory.TaskStatus(text)) {
		case "active":
		case "done":
			if !all && !notClosed(r, text) {
				return false
			}
		default:
			return false
		}
		return want == "" || memory.FrontMatter(text, "epic") == want
	}, prs)
	return board.Status(tasks, snap), want, nil
}

// runStatus is `status`. Ported from cmd_status (dotfiles task/epic.sh).
func runStatus(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	pr, json, all := false, false, false
	rest, err := e.parse("status [epic] [--pr] [--json] [--all]", args, 1, opts{"--pr": &pr, "--json": &json, "--all": &all})
	if err != nil {
		return err
	}
	want := value(rest, 0)
	rows, _, err := e.statusRows(want, all, pr)
	if err != nil {
		return err
	}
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
