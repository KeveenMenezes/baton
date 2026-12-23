package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent/claude"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
)

// What the life-cycle commands (new, close, park, agent, epic) need on screen. These are the seam between the
// commands that work on notes and worktrees and internal/screen, which knows the multiplexer: the commands call only
// these, and this file is the only one that drives the screen for them.

// openOpts says what `open` does once the task has a place: start the implementer, bring it to the front.
type openOpts struct {
	Agent bool // start (or find) the implementer
	Focus bool // focus the task's workspace and tab
}

// place is something on screen that belongs to a task: a workspace of its own, or a tab of its epic's workspace.
type place = screen.Place

// errNotOnScreen: the multiplexer shows nothing (none) or is not running; the caller prints what to run instead.
var errNotOnScreen = errors.New("not on screen")

// refreshEpic rewrites an epic's generated task block: set by the epic commands; nil until they are registered.
var refreshEpic func(e *env, root int, epic string)

// screenOf is the screen service the life-cycle commands and the effects use.
func (e *env) screenOf() *screen.Service {
	return &screen.Service{
		Mux: e.muxOf(e.errw), Runtime: claude.Runtime{}, Env: e.screenEnv(), Roles: !e.CycleOff,
		Warn: e.warn, Info: e.info, NewID: newSession, Prog: e.Prog, Now: host.Now,
		Desk: desk{e},
		Preflight: func(ctx context.Context, t screen.Task) []string {
			r, err := e.task(t.ID)
			if err != nil {
				return nil
			}
			return e.preflight(ctx, r)
		},
	}
}

// screenTask is a task as the screen sees it: its folders, its notes, its epic.
func (e *env) screenTask(r store.Ref) screen.Task {
	t := screen.Task{ID: r.ID, Dir: r.Dir, NoteDir: r.NoteDir, Notes: taskNotes{e, r}}
	text, _ := store.ReadNote(note(r))
	t.Epic = e.epicIn(e.taskRoot(r), memory.FrontMatter(text, "epic")) // the epic of the task's own space
	return t
}

// taskRoot is the index of the root a task belongs to (-1 when none).
func (e *env) taskRoot(r store.Ref) int {
	if i := e.st.RootOf(r.Dir); i >= 0 {
		return i
	}
	return e.st.RootOf(r.Note)
}

// epicOf is the epic as the screen needs it (ID "": none, or its note is gone), the folder's space first: for an
// epic the user names. A task's epic is epicIn its own root.
func (e *env) epicOf(id string) screen.Epic {
	return e.epicIn(e.st.Prefer, id)
}

// epicIn is epicOf looked for in root i first: two spaces may share an epic's id (each has its 0-loose).
func (e *env) epicIn(i int, id string) screen.Epic {
	if id == "" {
		return screen.Epic{}
	}
	if got, ok := e.st.EpicIn(i, id); ok {
		return e.screenEpic(i, got)
	}
	j, got, ok := e.st.Epic(id)
	if !ok {
		return screen.Epic{}
	}
	return e.screenEpic(j, got)
}

// allEpics is every epic of every space, each from its own root (an id two spaces share is there twice).
func (e *env) allEpics() []screen.Epic {
	var out []screen.Epic
	for _, f := range e.st.EpicFolders() {
		if i := e.st.RootOf(f.Dir); i >= 0 {
			out = append(out, e.screenEpic(i, f.ID))
		}
	}
	return out
}

// epicRoot is the root an epic on screen belongs to (its code folder's), -1 when none.
func (e *env) epicRoot(ep screen.Epic) int {
	if ep.Dir == "" {
		return -1
	}
	return e.st.RootOf(ep.Dir)
}

// screenEpic is epic id of root i as the screen needs it.
// Ported from epic_label / epic_short / epic_dir (dotfiles task/epic.sh).
func (e *env) screenEpic(i int, id string) screen.Epic {
	text, _ := store.ReadNote(e.st.EpicNoteIn(i, id))
	label, short := e.epicNames(i, id, text)
	return screen.Epic{ID: id, Dir: filepath.Join(e.st.Roots[i], "_epics", id), Label: label, Short: short}
}

// epicNames are the label ("short · title") and the short name (the group) of epic id of root i on screen, from
// its note's text. Two spaces may share an epic's id (each has its 0-loose, made alike): the workspace is found by
// these names, so the epic of a later space gets its space's name after the short one ("Loose (personal)"), or
// the two would be one workspace and one WIP token.
func (e *env) epicNames(i int, id, text string) (label, short string) {
	short, title := memory.FrontMatter(text, "short"), memory.FrontMatter(text, "title")
	for j := 0; j < i; j++ {
		if e.st.EpicNoteIn(j, id) != "" {
			short = or(short, title) + " (" + or(e.space(i), strconv.Itoa(i+1)) + ")"
			break
		}
	}
	label = short + " · " + title
	if short == "" {
		short = label
	}
	return label, short
}

// selfPane is the pane this command runs in: never counted busy, closed last.
func selfPane() string {
	if p := host.Getenv("HERDR_PANE_ID"); p != "" {
		return p
	}
	return host.Getenv("TMUX_PANE")
}

// openOnScreen puts the task on screen (its workspace or tab, the panels, the WIP warning; unparks it) and, as
// asked, starts its implementer and focuses it. A closed task is reopened first; one without a stage starts in build
// with its implementer. Ported from cmd_open / task_up (dotfiles bin/task, task/layout.sh).
func (e *env) openOnScreen(r store.Ref, o openOpts) error {
	reopened, err := e.restore(r)
	if err != nil {
		return err
	}
	name, err := e.screenOf().Open(context.Background(), e.screenTask(r), o.Agent, o.Focus)
	if err != nil {
		return err
	}
	if name != "" {
		e.info("implementer: " + name)
	}
	err = e.startBuild(r, reopened, o.Agent)
	if reopened {
		// closed: goes last, so an open that failed on the way is a reopening again the next time
		if err == nil {
			err = e.st.DelField(r.Note, "closed")
		}
		if err != nil {
			return fmt.Errorf("%s not reopened: %w", r.ID, err)
		}
	}
	if err != nil {
		e.warn(cycle.Label(r.ID) + ": not started in build: " + err.Error())
	}
	if o.Focus {
		e.closePopup()
	}
	return nil
}

// folderOnScreen focuses the workspace labeled as dir's base name, created with its shell in dir when there is none
// (made true). A workspace of another folder with the same base name is not it: then the label has the parent too.
func (e *env) folderOnScreen(dir string, focus bool) (label string, made bool, err error) {
	ctx, m := context.Background(), e.muxOf(e.errw)
	if mux.IsHeadless(m) {
		return "", false, errNotOnScreen
	}
	snap, err := m.Snapshot(ctx)
	if err != nil {
		return "", false, err
	}
	base, ws := filepath.Base(dir), ""
	label = base
	long := filepath.Join(filepath.Base(filepath.Dir(dir)), base)
	for _, w := range snap.Workspaces {
		if w.Label == long {
			label, ws = long, w.ID
			break
		}
		if w.Label != base || ws != "" {
			continue
		}
		if panes, _ := m.Panes(ctx, w.ID); ofAnotherFolder(panes, dir) {
			label = long
		} else {
			ws = w.ID
		}
	}
	if ws == "" {
		if ws, _, _, err = m.CreateWorkspace(ctx, dir, label, ""); err != nil {
			return "", false, err
		}
		made = true
	}
	if focus {
		if err := m.Focus(ctx, mux.Focus{Workspace: ws}); err != nil {
			return label, made, err
		}
		e.closePopup()
	}
	return label, made, nil
}

// ofAnotherFolder says whether a workspace labeled as dir's base name is of another folder with that name: a pane is
// in it, and none is in dir. Panes elsewhere (the user moved) say nothing.
func ofAnotherFolder(panes []mux.Pane, dir string) bool {
	resolve := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return p
	}
	base, other := filepath.Base(dir), false
	dir = resolve(dir)
	for _, p := range panes {
		if p.Cwd == "" {
			continue
		}
		for d := resolve(p.Cwd); d != filepath.Dir(d); d = filepath.Dir(d) {
			if d == dir {
				return false
			}
			other = other || filepath.Base(d) == base
		}
	}
	return other
}

// closePopup: herdr's prefix+ctrl+p runs gh-dash with TASK_IN_POPUP=1; once a task is on screen the popup goes
// (herdr kills what runs in it, this command included, so it is the last step). Ported from popup_close
// (dotfiles bin/task).
func (e *env) closePopup() {
	if !e.InPopup {
		return
	}
	if p, ok := e.muxOf(e.errw).(mux.Popups); ok {
		_ = p.ClosePopup(context.Background()) // a popup already gone is what was asked
	}
}

// busyOnScreen lists the reasons not to close or park the task: "agent: …" (a working or blocked agent, never
// closed) and, unless agentsOnly, "proc: …" (a pane running something besides a shell). self is the pane running
// the command (never counted). Without a screen (mux none) the agents come from the registry their hooks feed, as
// park reads them. Ported from task_busy (dotfiles task/layout.sh).
func (e *env) busyOnScreen(r store.Ref, agentsOnly bool, self string) ([]string, error) {
	return e.screenOf().Busy(context.Background(), e.screenTask(r), agentsOnly, self)
}

// placesOnScreen lists what the task has on screen. Ported from task_places (dotfiles task/layout.sh).
func (e *env) placesOnScreen(r store.Ref) []place {
	s := e.screenOf()
	if mux.IsHeadless(s.Mux) {
		return nil
	}
	ps, _ := s.Places(context.Background(), e.screenTask(r))
	return ps
}

// closeOnScreen closes places; the one holding the self pane is closed last, from a detached process after
// closeDelay (closing it inline would end this command mid-call; the pane's SIGHUP does not reach a process in its
// own session). Ported from close_places (dotfiles bin/task).
func (e *env) closeOnScreen(ps []place, self string) {
	if len(ps) == 0 {
		return
	}
	s := e.screenOf()
	own := s.ClosePlaces(context.Background(), ps, self)
	if own == nil {
		return
	}
	if err := life.Spawn(filepath.Join(stateHome(e), "task", "close.log"), "__close-place", own.Kind, own.ID); err != nil {
		e.warn("close " + own.Kind + " " + own.ID + ": " + err.Error())
		_ = s.ClosePlace(context.Background(), *own)
	}
}

// closeDelay is how long __close-place waits before closing: the command that spawned it ends first.
var closeDelay = 500 * time.Millisecond

func init() {
	register(Command{Name: "__close-place", Usage: "__close-place workspace|tab <id>", Run: func(args []string, out, errw io.Writer) error {
		e, err := newEnv(out, errw)
		if err != nil {
			return err
		}
		if len(args) != 2 || args[0] != "workspace" && args[0] != "tab" {
			return e.usage("__close-place workspace|tab <id>")
		}
		time.Sleep(closeDelay)
		return e.screenOf().ClosePlace(context.Background(), place{Kind: args[0], ID: args[1]})
	}})
}

// wipOnScreen refreshes the epic's WIP token on screen (visual_wip, dotfiles task/visual.sh).
func (e *env) wipOnScreen(ep screen.Epic) {
	e.screenOf().WIP(context.Background(), ep)
}

// desk is what the screen reads and runs through the CLI: the epic's tasks, the panels' command line, the close.
type desk struct{ e *env }

func (d desk) card(r store.Ref, text string) screen.Card {
	bt := d.e.boardTask(0, r, text, false)
	return screen.Card{
		Task: d.e.screenTask(r), Done: memory.TaskStatus(text) == "done",
		Idle: time.Duration(bt.IdleS) * time.Second, Next: memory.SectionFirstLine(text, "Next step"),
	}
}

// Tasks lists the epic's open tasks (status active, ativa or done). Ported from the loop of epic_open_tasks
// (dotfiles task/layout.sh).
func (d desk) Tasks(ep screen.Epic) []screen.Card {
	var out []screen.Card
	root := d.e.epicRoot(ep)
	for _, r := range d.e.st.Tasks() {
		if strings.HasPrefix(r.ID, ".") || root >= 0 && d.e.taskRoot(r) != root { // the epic's own space only
			continue
		}
		text, err := store.ReadNote(note(r))
		if err != nil || memory.FrontMatter(text, "epic") != ep.ID {
			continue
		}
		switch memory.TaskStatus(text) {
		case "active", "ativa", "done":
			out = append(out, d.card(r, text))
		}
	}
	return out
}

// Card reads one task.
func (d desk) LooseEpic(t screen.Task) (screen.Epic, error) {
	r, err := d.e.task(t.ID)
	if err != nil {
		return screen.Epic{}, err
	}
	i := d.e.st.RootOf(note(r))
	id, err := d.e.looseEpic(i)
	if err != nil {
		return screen.Epic{}, err
	}
	if err := d.e.setEpic(r, id); err != nil {
		return screen.Epic{}, err
	}
	d.e.refreshEpicBlock(i, id)
	return d.e.epicIn(i, id), nil
}

func (d desk) Card(t screen.Task) screen.Card {
	r, err := d.e.task(t.ID)
	if err != nil {
		return screen.Card{Task: t}
	}
	text, _ := store.ReadNote(note(r))
	return d.card(r, text)
}

// Cmd is a command line that runs this binary in a pane (a panel: board, cycle, map), valid in sh/zsh/nu (whole
// tokens quoted); the pane starts from the multiplexer's environment, so the settings set here go along.
// Ported from task_cmd (dotfiles task/layout.sh).
func (d desk) Cmd(args ...string) string {
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	line := "/usr/bin/env"
	for _, v := range []string{"BATON_CONFIG", "BATON_PROG", "TASK_LAYOUT", "TASK_CYCLE", "TASK_CLAUDE_DIRS", "TASK_AZ", "TASK_GH", "TASK_DIRENV"} {
		if x := host.Getenv(v); x != "" {
			line += " " + q(v+"="+x)
		}
	}
	line += " " + q(selfBin())
	for _, a := range args {
		line += " " + q(a)
	}
	return line
}

// HasMap says whether the task's change map has a node. Ported from cycle_has_map (dotfiles task/cycle.sh).
func (d desk) HasMap(t screen.Task) bool {
	m, err := d.e.st.Map(t.NoteDir)
	return err == nil && len(m.Nodes) > 0
}

// EpicLog adds a line to the epic note's Log.
func (d desk) EpicLog(ep screen.Epic, text string) {
	if f := d.e.epicNote(ep); f != "" {
		if err := d.e.st.Log(f, text, host.Now(), d.e.LogKeep); err != nil {
			d.e.warn(err.Error())
		}
	}
}

// Refresh rewrites the epic's generated block after a park (refresh_epic_block): the epic commands own it.
func (d desk) Refresh(ep screen.Epic) {
	if refreshEpic != nil && ep.ID != "" {
		refreshEpic(d.e, d.e.epicRoot(ep), ep.ID)
	}
}

// epicNote is the note of an epic on screen: in its own root, else wherever its id is.
func (e *env) epicNote(ep screen.Epic) string {
	return e.epicNoteIn(e.epicRoot(ep), ep.ID)
}

// epicNoteIn is the note of epic id in root i, else wherever its id is ("" when none).
func (e *env) epicNoteIn(i int, id string) string {
	if f := e.st.EpicNoteIn(i, id); f != "" {
		return f
	}
	return e.st.EpicNote(id)
}

// Exit closes a task that is done or discarded in the same step (ADR 0015); what kept it open goes to the closing
// message (env.exitNote). yes: no questions, so unmerged code stays open.
// Ported from cycle_exit (dotfiles task/cycle.sh), which asked on a terminal.
func (d desk) Exit(_ context.Context, t screen.Task, _ string, yes bool) error {
	r, err := d.e.task(t.ID)
	if err != nil {
		return err
	}
	if why := d.e.closeFinished(r, !yes && life.TTY()); why != "" {
		d.e.exitNote = " · not closed: " + why
	} else {
		d.e.exitNote = " · closed (the branches stay)"
	}
	return nil
}
