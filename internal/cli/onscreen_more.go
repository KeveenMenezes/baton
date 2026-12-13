package cli

import (
	"context"
	"fmt"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

// More of the seam to internal/screen (onscreen.go), for the commands of new --review, epic, move and relink.

// roleOnScreen starts (or finds) the task's role agent in its tab, focused, and sends it prompt.
// Ported from role_up + herdr agent prompt in cmd_review (dotfiles bin/task).
func (e *env) roleOnScreen(r store.Ref, role, prompt string) error {
	ro, err := roleOf(role)
	if err != nil {
		return err
	}
	ctx := context.Background()
	s := e.screenOf()
	name, err := s.Agent(ctx, e.screenTask(r), ro, true)
	if err != nil || prompt == "" {
		return err
	}
	return s.Mux.Prompt(ctx, name, prompt)
}

// openEpicOnScreen focuses the epic's control tab (its workspace made when missing) and puts the hub pane up with
// board. The controller agent (agent) stays with the bash task until 5c: here it only says how to start it.
// Ported from epic_open (dotfiles task/epic.sh).
func (e *env) openEpicOnScreen(epic string, agent, focus, board bool) error {
	s := e.screenOf()
	ctx := context.Background()
	if mux.IsHeadless(s.Mux) {
		return errNotOnScreen
	}
	if err := s.EpicOpen(ctx, e.epicOf(epic), focus, board); err != nil {
		return fmt.Errorf("%w: %w", errNotOnScreen, err)
	}
	if agent {
		e.info("the controller: task agent " + epic + " controller")
	}
	return nil
}

// relayoutOnScreen moves the epic's tasks on screen to the current layout. Ported from epic_relayout.
func (e *env) relayoutOnScreen(epic string) error {
	return e.relayout(e.out, epic, true)
}

// epicOnScreen says whether the epic has its workspace on screen ("" when not) and its agents' status there.
// Ported from the workspace part of epic_list (dotfiles task/epic.sh).
func (e *env) epicOnScreen(epic string) (workspace, agents string) {
	return e.screenOf().EpicPlace(context.Background(), e.epicOf(epic))
}

// closeEpicOnScreen closes the epic's workspace, refused while one of its agents is working or blocked (their
// names). Ported from the workspace part of epic_close (dotfiles task/epic.sh).
func (e *env) closeEpicOnScreen(epic string) (busy []string, err error) {
	return e.screenOf().EpicClose(context.Background(), e.epicOf(epic))
}

// autoparkEpicOnScreen parks the epic's idle tasks past the limit (task epic sync runs it after the sync).
// Ported from autopark_epic (dotfiles task/layout.sh).
func (e *env) autoparkEpicOnScreen(epic string) {
	lines, _ := e.screenOf().Autopark(context.Background(), e.epicOf(epic), false)
	for _, l := range lines {
		e.info(l)
	}
}

// moveOnScreen puts a moved task's workspace in its new epic's group (and refreshes both WIP tokens); it says
// what happened, or that the task stays where it is until it is opened again. Ported from cmd_move.
func (e *env) moveOnScreen(r store.Ref, from, to string) string {
	return e.screenOf().Move(context.Background(), e.screenTask(r), e.epicOf(from), e.epicOf(to))
}

// rolesOnScreen lists the roles of the task whose agents are running now (by the session ids of its note): relink
// --rename stops them with the screen and resumes them by id in the new folder. Ported from cmd_relink.
func (e *env) rolesOnScreen(r store.Ref) []string {
	return e.screenOf().Running(context.Background(), e.screenTask(r))
}
