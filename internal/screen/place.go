package screen

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// placement is where the task lives on screen: its own workspace and its main tab ("dev", else the first one).
// down: the multiplexer did not answer (the role effects only warn).
type placement struct {
	ws, main string
	label    string // the task's label: its tabs in the epic's workspace are "<label> · review" (tabs layout)
	name     string // the agent's name when it is not the task role's (the epic's controller)
	title    string // the agent's session title when it is not the task's label (the epic's)
	own      bool   // the task has its own workspace (its tabs are "review", "test")
	down     bool   // the multiplexer did not answer
	headless bool   // a multiplexer that shows nothing (none): the agents' commands are printed
}

// place finds the task on screen, opening it when it is not (Up: its workspace or tab, its panels, the WIP
// check). Without a Desk (the life cycle is not wired: tests) a task not on screen goes back to the caller; task_up
// opened it in the bash. Ported from task_live / task_up (dotfiles task/layout.sh).
func (s *Service) place(ctx context.Context, t Task) (placement, error) {
	if mux.IsHeadless(s.Mux) { // none: nothing to place; the commands are printed
		return placement{headless: true}, nil
	}
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return placement{down: true}, nil
	}
	ws, tab, own, ok := live(snap, t)
	if !ok {
		if s.Desk == nil {
			return placement{}, errHandBack
		}
		if ws, tab, err = s.Up(ctx, t); err != nil {
			return placement{}, err
		}
		own = s.Mode(ctx) == "workspaces"
	}
	return placement{ws: ws, main: tab, own: own, label: board.Label(t.ID)}, nil
}

// roleTab is the role's tab: the implementer's is the main tab; the reviewer and the tester always have their own
// ("review", "test"), made when missing with the pane labeled with the role. Ported from task_role_tab
// (dotfiles task/layout.sh).
func (s *Service) roleTab(ctx context.Context, t Task, p placement, r model.Role) (string, error) {
	var name string
	switch r {
	case model.RoleReviewer:
		name = "review"
	case model.RoleTester:
		name = "test"
	default:
		return p.main, nil
	}
	if !p.own {
		name = p.label + " · " + name
	}
	tabs, err := s.Mux.Tabs(ctx, p.ws)
	if err != nil {
		return "", err
	}
	for _, tb := range tabs {
		if tb.Label == name {
			return tb.ID, nil
		}
	}
	tab, pane, err := s.Mux.CreateTab(ctx, p.ws, t.Dir, name)
	if err != nil {
		return "", err
	}
	if pane != "" {
		_ = s.Mux.RenamePane(ctx, pane, string(r))
	}
	return tab, nil
}

// rolePane is the pane the role runs in: the one labeled with the role; else the tab's first pane (the
// implementer's: a split to its left when that one belongs to another role). Ported from role_pane
// (dotfiles task/epic.sh), for the task roles and the epic's controller.
func (s *Service) rolePane(ctx context.Context, t Task, p placement, tab string, r model.Role) (string, error) {
	panes, err := s.Mux.Panes(ctx, p.ws)
	if err != nil {
		return "", err
	}
	var root *mux.Pane
	for i := range panes {
		if panes[i].TabID != tab {
			continue
		}
		if panes[i].Label == string(r) {
			return panes[i].ID, nil
		}
		if root == nil {
			root = &panes[i]
		}
	}
	if root == nil {
		return "", fmt.Errorf("no pane in tab %s", tab)
	}
	pane := root.ID
	if (r == model.RoleImplementer || r == model.RoleController) && root.Label != "" {
		if pane, err = s.Mux.Split(ctx, root.ID, "right", t.Dir, 0.55); err != nil {
			return "", err
		}
		_ = s.Mux.Swap(ctx, pane, root.ID)
	}
	_ = s.Mux.RenamePane(ctx, pane, string(r))
	return pane, nil
}

// roleUp finds the role's agent, or starts it, and returns its name: the live agent of the role's session
// (renamed when its name differs); an agent holding the role's name whose session changed (/clear: the new one is
// adopted, the old kept in previous_<role>); else a new agent in the role's pane, resuming the session when the
// runtime has its transcript. Ported from role_up (dotfiles task/epic.sh): a task's roles, and the epic's
// controller (p.name and p.title set, its note in t.Notes).
func (s *Service) roleUp(ctx context.Context, t Task, p placement, r model.Role, focus bool) (string, error) {
	var tab string
	if !p.headless {
		var err error
		if tab, err = s.roleTab(ctx, t, p, r); err != nil {
			return "", err
		}
	}
	name := s.name(t, r)
	if p.name != "" {
		name = p.name
	}
	title := board.Label(t.ID)
	if p.title != "" {
		title = p.title
	}
	key := "session_" + string(r)
	uuid := t.Notes.Field(key)
	if a, ok := s.agentOf(ctx, uuid); ok {
		if a.Name != name && !p.headless {
			_ = s.Mux.RenameAgent(ctx, a.PaneID, name)
		}
		if focus && !p.headless {
			_ = s.Mux.Focus(ctx, mux.Focus{Workspace: p.ws, Tab: tab, Agent: a.PaneID})
		}
		return name, nil
	}
	if a, ok, err := s.Mux.Agent(ctx, name); err == nil && ok {
		if a.Session != "" && a.Session != uuid {
			if uuid != "" {
				prev := t.Notes.Field("previous_" + string(r))
				if prev != "" {
					prev = "," + prev
				}
				_ = t.Notes.SetField("previous_"+string(r), uuid+prev)
			}
			_ = t.Notes.SetField(key, a.Session)
		}
		return name, nil
	}
	if uuid == "" {
		uuid = s.NewID()
		if err := t.Notes.SetField(key, uuid); err != nil {
			return "", err
		}
	}
	var pane string
	if !p.headless {
		var err error
		if pane, err = s.rolePane(ctx, t, p, tab, r); err != nil {
			return "", err
		}
	}
	effort := s.Env.Effort[string(r)]
	if effort == "" && r == model.RoleReviewer {
		effort = "high" // cycle_brief_role: the reviewer runs with effort high
	}
	var dirs []string
	if t.NoteDir != "" && t.NoteDir != t.Dir { // the note is in the vault
		dirs = []string{t.NoteDir}
	}
	resume := t.Notes.SessionExists(uuid)
	if s.Info != nil {
		if resume {
			s.Info(name + ": resuming session " + uuid)
		} else {
			s.Info(name + ": new session " + uuid)
		}
	}
	args := s.Runtime.Args(agent.Spec{
		Role: r, Label: title, RolesDir: s.Env.RolesDir, Session: uuid,
		Resume: resume, Model: s.Env.Model[string(r)], Effort: effort,
		Window1M: s.Env.Window1M[string(r)], Dirs: dirs,
	})
	if focus && !p.headless {
		_ = s.Mux.Focus(ctx, mux.Focus{Workspace: p.ws, Tab: tab})
	}
	start := mux.Start{Name: name, Kind: s.Env.AgentKind, Pane: pane, Dir: t.Dir, Args: args}
	// a pane that was just made is still loading its shell (direnv, prompt): retry while the multiplexer says so
	var err error
	for tries := 0; ; tries++ {
		err = s.Mux.StartAgent(ctx, start)
		if !errors.Is(err, mux.ErrShellLoading) || tries >= 40 {
			break
		}
		s.sleep(250 * time.Millisecond)
	}
	if errors.Is(err, mux.ErrAgentNotReady) { // waiting on the trust prompt: named anyway, as role_up does
		s.Warn(fmt.Sprintf("%s is waiting in pane %s (first time in this folder tree: accept the trust prompt once)", name, pane))
		return name, nil
	}
	if err != nil {
		return "", fmt.Errorf("start %s: %w", name, err)
	}
	return name, nil
}

func (s *Service) sleep(d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(d)
		return
	}
	time.Sleep(d)
}
