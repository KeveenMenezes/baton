package screen

import (
	"context"
	"fmt"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// EpicOpen focuses the epic's control tab (its workspace made when missing) and puts the hub pane up with hub.
// Ported from epic_open (dotfiles task/epic.sh); its --agent is Controller.
func (s *Service) EpicOpen(ctx context.Context, e Epic, focus, hub bool) error {
	ws, err := s.EpicUp(ctx, e)
	if err != nil {
		return err
	}
	if focus {
		f := mux.Focus{Workspace: ws}
		if snap, err := s.Mux.Snapshot(ctx); err == nil {
			if tab, ok := tabIn(snap, ws, "control"); ok {
				f.Tab = tab
			}
		}
		_ = s.Mux.Focus(ctx, f)
	}
	if hub {
		s.HubUp(ctx, e)
	}
	return nil
}

// Controller finds or starts the epic's controller agent in the left pane of its control tab (the workspace and
// the tab made when missing) and returns its name. notes and noteDir are the epic's note (its session_controller;
// a vault note's folder is added to the agent's). With mux none the start command is printed, as for a task.
// Ported from role_up epic … controller (dotfiles task/epic.sh).
func (s *Service) Controller(ctx context.Context, e Epic, notes Notes, noteDir, ref string, focus bool) (string, error) {
	t := Task{ID: e.ID, Dir: e.Dir, NoteDir: noteDir, Notes: notes}
	p := placement{headless: mux.IsHeadless(s.Mux), name: agent.EpicName(e.ID, ref), title: first(e.Label, e.ID)}
	if !p.headless {
		ws, err := s.EpicUp(ctx, e)
		if err != nil {
			return "", err
		}
		p.ws, p.own = ws, true
		tabs, err := s.Mux.Tabs(ctx, ws)
		if err != nil {
			return "", err
		}
		for _, tb := range tabs {
			if tb.Label == "control" {
				p.main = tb.ID
				break
			}
		}
		if p.main == "" {
			if p.main, _, err = s.Mux.CreateTab(ctx, ws, e.Dir, "control"); err != nil {
				return "", fmt.Errorf("no tab for the epic %s's controller: %w", e.ID, err)
			}
		}
	}
	return s.roleUp(ctx, t, p, model.RoleController, focus)
}

// EpicPlace is the epic's control workspace on screen ("" when none) and its agents' status there.
// Ported from the workspace part of epic_list (dotfiles task/epic.sh).
func (s *Service) EpicPlace(ctx context.Context, e Epic) (ws, agents string) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", ""
	}
	if w, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok {
		return w.ID, w.AgentStatus
	}
	return "", ""
}

// EpicClose closes the epic's control workspace; refused (the busy agents' names) while one of its agents is
// working or blocked. Nothing on screen is not an error. Ported from the workspace part of epic_close.
func (s *Service) EpicClose(ctx context.Context, e Epic) (busy []string, err error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, nil
	}
	w, ok := board.EpicWorkspace(snap, e.Label, e.Short)
	if !ok {
		return nil, nil
	}
	for _, a := range snap.Agents {
		if a.WorkspaceID == w.ID && mux.Busy(a.Status) {
			busy = append(busy, first(a.Name, a.PaneID))
		}
	}
	if len(busy) > 0 {
		return busy, nil
	}
	if err := s.Mux.CloseWorkspace(ctx, w.ID); err != nil {
		return nil, fmt.Errorf("could not close the epic's workspace: %w", err)
	}
	return nil, nil
}

// Move puts a moved task's own workspace in its new epic's group and refreshes both WIP tokens; it says what
// happened, or that the task stays where it is until it is opened again ("" when it is not on screen).
// Ported from cmd_move (dotfiles task/epic.sh).
func (s *Service) Move(ctx context.Context, t Task, from, to Epic) string {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return ""
	}
	if w, ok := board.TaskWorkspace(snap, t.ID); ok && s.Mux.Groups(ctx) {
		g := groupNow(snap, to)
		if err := s.Mux.SetGroup(ctx, w.ID, g); err != nil {
			return ""
		}
		s.WIP(ctx, from)
		s.WIP(ctx, to)
		return fmt.Sprintf("%s: workspace now in %s", board.Label(t.ID), g)
	}
	if _, _, _, ok := live(snap, t); ok {
		return fmt.Sprintf("on screen it stays where it is until it is opened again (%[2]s park %[1]s, then %[2]s open %[1]s)", t.ID, s.prog())
	}
	return ""
}

// Running lists the task's roles whose agents are running now, found by the session ids of its note.
// Ported from the agent_of_session loop of cmd_relink (dotfiles task/relink.sh).
func (s *Service) Running(ctx context.Context, t Task) []string {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range taskRoles {
		u := t.Notes.Field("session_" + string(r))
		if u == "" {
			continue
		}
		for _, a := range snap.Agents {
			if a.Session == u {
				out = append(out, string(r))
				break
			}
		}
	}
	return out
}
