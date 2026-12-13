package screen

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// Move is one line of a relayout plan: the action (control, off, park, keep, move, stay), the task ("-" for the
// control workspace) and what it means.
type Move struct {
	Action, ID, Detail string
}

// RelayoutPlan plans an existing epic's move to the current layout, per open task: park (done upstream, or idle
// with a Next step, nothing running), move to its own workspace (workspaces layout; the panes are moved, so the
// agents keep running), keep (an agent works or is blocked: run it again later) or stay.
// Ported from relayout_plan (dotfiles task/layout.sh).
func (s *Service) RelayoutPlan(ctx context.Context, e Epic) ([]Move, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	mode := s.Mode(ctx)
	control := "(no workspace yet: created on epic open)"
	if w, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok {
		control = w.ID
	}
	if mode == "workspaces" {
		control += fmt.Sprintf(" · group %q", groupNow(snap, e))
	}
	plan := []Move{{"control", "-", control + " · hub (+ the controller on demand)"}}
	if s.Desk == nil {
		return plan, nil
	}
	for _, c := range s.Desk.Tasks(e.ID) {
		_, _, own, ok := live(snap, c.Task)
		if !ok {
			plan = append(plan, Move{"off", c.ID, "not on screen (nothing to do)"})
			continue
		}
		busy := s.busy(ctx, snap, c.Task, false, "")
		var agents []string
		for _, b := range busy {
			if a, ok := strings.CutPrefix(b, "agent: "); ok {
				agents = append(agents, a)
			}
		}
		idle := c.Idle >= time.Duration(s.Env.ParkHours)*time.Hour
		switch {
		case (c.Done || idle) && len(busy) == 0 && (c.Done || c.Next != ""):
			why := "idle " + Dur(c.Idle)
			if c.Done {
				why = "done upstream"
			}
			plan = append(plan, Move{"park", c.ID, why})
		case len(agents) > 0:
			plan = append(plan, Move{"keep", c.ID, strings.Join(agents, ";") + "; run relayout again later"})
		case mode == "workspaces" && !own:
			plan = append(plan, Move{"move", c.ID, fmt.Sprintf("tab %q → workspace %q (dev / review / bg)",
				board.Label(c.ID), board.WSLabel(c.ID))})
		default:
			plan = append(plan, Move{"stay", c.ID, "open, already in the " + mode + " layout"})
		}
	}
	return plan, nil
}

// Relayout applies a plan: the control workspace (in its group, with the hub), then each task parked or moved; a
// working or blocked agent is never closed. Ported from epic_relayout (dotfiles task/layout.sh).
func (s *Service) Relayout(ctx context.Context, e Epic, plan []Move) error {
	ws, err := s.EpicUp(ctx, e)
	if err != nil {
		return err
	}
	mode := s.Mode(ctx)
	if mode == "workspaces" {
		if snap, err := s.Mux.Snapshot(ctx); err == nil {
			for _, w := range snap.Workspaces {
				if w.ID == ws && w.Group == "" {
					if err := s.Mux.SetGroup(ctx, ws, first(e.Short, e.Label)); err != nil {
						s.Warn("could not set the group of the control workspace")
					}
				}
			}
		}
	}
	s.HubUp(ctx, e)
	for _, m := range plan {
		t := Task{ID: m.ID, Epic: e}
		if s.Desk != nil && m.Action != "control" {
			t = s.Desk.Card(Task{ID: m.ID, Epic: e}).Task
		}
		switch m.Action {
		case "park":
			if err := s.Park(ctx, t, "relayout, "+m.Detail, false); err != nil {
				s.Warn(err.Error())
			}
		case "move":
			if err := s.relayoutMove(ctx, t); err != nil {
				s.Warn(fmt.Sprintf("%s: %v", t.ID, err))
			}
		case "keep":
			s.Warn(fmt.Sprintf("%s kept where it is: %s", m.ID, m.Detail))
		}
	}
	if s.Desk != nil {
		s.Desk.EpicLog(e.ID, "relayout to the "+mode+" layout")
	}
	s.WIP(ctx, e)
	return nil
}

// HubUp is the hub pane in the epic's control tab, right of the controller (else of its first pane), made when
// missing. Ported from hub_pane_up (dotfiles task/hub.sh).
func (s *Service) HubUp(ctx context.Context, e Epic) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil || s.Desk == nil {
		return
	}
	w, ok := board.EpicWorkspace(snap, e.Label, e.Short)
	if !ok {
		return
	}
	tab, ok := tabIn(snap, w.ID, "control")
	if !ok {
		return
	}
	ps, _ := s.Mux.Panes(ctx, w.ID)
	base := ""
	for _, p := range ps {
		if p.TabID != tab {
			continue
		}
		if p.Label == "hub" {
			return
		}
		if base == "" || p.Label == "controller" {
			base = p.ID
		}
	}
	if base == "" {
		return
	}
	p, err := s.Mux.Split(ctx, base, "right", e.Dir, 0.55) // the left pane keeps 55%
	if err != nil {
		s.Warn("could not open the hub pane")
		return
	}
	_ = s.Mux.RenamePane(ctx, p, "hub")
	if err := s.Mux.Run(ctx, p, s.Desk.Cmd("hub", "--pane", e.ID)); err != nil {
		s.Warn("could not start the hub in " + p)
	}
}

// relayoutMove moves a task's live panes from its tab in the epic's workspace into a workspace of its own: the
// implementer and the tester to dev (side by side), the reviewer to review, anything else (and the old bg tab) to
// bg. Ported from relayout_move (dotfiles task/layout.sh).
func (s *Service) relayoutMove(ctx context.Context, t Task) error {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return err
	}
	epicWS, ok := board.EpicWorkspace(snap, t.Epic.Label, t.Epic.Short)
	if !ok {
		return nil
	}
	label := board.Label(t.ID)
	old, ok := tabIn(snap, epicWS.ID, label)
	if !ok {
		return nil
	}
	ws, dev, root, err := s.Mux.CreateWorkspace(ctx, t.Dir, board.WSLabel(t.ID), groupNow(snap, t.Epic))
	if err != nil {
		return fmt.Errorf("the multiplexer did not create the workspace: %w", err)
	}
	_ = s.Mux.RenameTab(ctx, dev, "dev")
	ps, err := s.Mux.Panes(ctx, epicWS.ID)
	if err != nil {
		return err
	}
	var moving, bg []mux.Pane
	bgTab, hasBg := tabIn(snap, epicWS.ID, label+" · bg")
	for _, p := range ps {
		switch {
		case p.TabID == old:
			moving = append(moving, p)
		case hasBg && p.TabID == bgTab:
			bg = append(bg, p)
		}
	}
	order := map[string]int{string(model.RoleImplementer): 0, string(model.RoleTester): 1, string(model.RoleReviewer): 2}
	rank := func(l string) int {
		if n, ok := order[l]; ok {
			return n
		}
		return 3
	}
	sort.SliceStable(moving, func(i, j int) bool { return rank(moving[i].Label) < rank(moving[j].Label) })
	tabs := map[string]string{} // label -> the last pane moved there (the next one goes under it)
	into := func(p mux.Pane, tab string) error {
		if last, ok := tabs[tab]; ok {
			if err := s.Mux.MovePane(ctx, p.ID, last, "down"); err != nil {
				return err
			}
			tabs[tab] = p.ID
			return nil
		}
		_, holder, err := s.Mux.CreateTab(ctx, ws, t.Dir, tab)
		if err != nil {
			return err
		}
		if err := s.Mux.MovePane(ctx, p.ID, holder, "down"); err != nil {
			return err
		}
		_ = s.Mux.ClosePane(ctx, holder)
		tabs[tab] = p.ID
		return nil
	}
	devAnchor := ""
	for _, p := range moving {
		var err error
		switch p.Label {
		case string(model.RoleImplementer), string(model.RoleTester):
			err = s.Mux.MovePane(ctx, p.ID, first(devAnchor, root), "right")
			if err == nil && (devAnchor == "" || p.Label == string(model.RoleImplementer)) {
				devAnchor = p.ID
			}
		case string(model.RoleReviewer):
			err = into(p, "review")
		default:
			err = into(p, "bg")
		}
		if err != nil {
			s.Warn(fmt.Sprintf("%s: could not move pane %s (%s)", t.ID, p.ID, p.Label))
		}
	}
	if devAnchor != "" { // the placeholder pane of the new dev tab goes once the implementer is there
		_ = s.Mux.ClosePane(ctx, root)
	}
	for _, p := range bg {
		if err := into(p, "bg"); err != nil {
			s.Warn(fmt.Sprintf("%s: could not move pane %s (bg)", t.ID, p.ID))
		}
	}
	// the emptied tabs of the epic's workspace go; one with a pane left (a move failed) stays
	left := map[string]bool{}
	if ps, err := s.Mux.Panes(ctx, epicWS.ID); err == nil {
		for _, p := range ps {
			left[p.TabID] = true
		}
		for _, tab := range []string{old, bgTab} {
			if tab != "" && !left[tab] {
				_ = s.Mux.CloseTab(ctx, tab)
			}
		}
	}
	s.relabel(ctx, t)
	s.info(t.ID + " → its own workspace")
	return nil
}
