package cli

import (
	"errors"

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
type place struct {
	Kind string // "workspace" | "tab"
	ID   string
}

// errNotOnScreen: the multiplexer shows nothing (none) or is not running; the caller prints what to run instead.
var errNotOnScreen = errors.New("not on screen")

// openOnScreen puts the task on screen (its workspace or tab, the panels, the WIP warning; unparks it) and, as
// asked, starts its implementer and focuses it. Ported from cmd_open / task_up (dotfiles bin/task, task/layout.sh).
func (e *env) openOnScreen(r store.Ref, o openOpts) error {
	_, _ = r, o
	return errNotOnScreen // filled in by the screen step (task-v2-lifecycle step 1)
}

// busyOnScreen lists the reasons not to close or park the task: "agent: …" (a working or blocked agent, never
// closed) and, unless agentsOnly, "proc: …" (a pane running something besides a shell). self is the pane running
// the command (never counted). Ported from task_busy (dotfiles task/layout.sh).
func (e *env) busyOnScreen(r store.Ref, agentsOnly bool, self string) []string {
	_, _, _ = r, agentsOnly, self
	return nil
}

// placesOnScreen lists what the task has on screen. Ported from task_places (dotfiles task/layout.sh).
func (e *env) placesOnScreen(r store.Ref) []place {
	_ = r
	return nil
}

// closeOnScreen closes places; the one holding the self pane goes last, from a detached process (closing it ends
// this one). Ported from close_places (dotfiles bin/task).
func (e *env) closeOnScreen(ps []place, self string) {
	_, _ = ps, self
}

// wipOnScreen refreshes the epic's WIP token on screen (visual_wip, dotfiles task/visual.sh).
func (e *env) wipOnScreen(epic string) {
	_ = epic
}
