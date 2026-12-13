package screen

import (
	"context"
	"fmt"
	"strings"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// VisualRow is one live workspace `visual sync` looks at: a task's own workspace or an epic's control workspace,
// where it is (label, group), where it belongs (NewLabel, NewGroup), the tokens it reports and the agents working
// or blocked in it (never touched: a rename changes the label only).
type VisualRow struct {
	Kind               string // task | epic
	WS, Label, Group   string
	NewLabel, NewGroup string
	Tokens             mux.Metadata
	Busy               []string // "name:status"
	Task               Task     // Kind task
	Epic               Epic     // Kind epic
}

// stageTokens are a task's workspace tokens: stage=build|check|ship|paused|none, needs_you=ready while a proposal
// waits for the user (cleared otherwise). Ported from visual_stage / visual_needs (dotfiles task/visual.sh).
func stageTokens(t Task) mux.Metadata {
	st := t.Notes.Cycle().State
	stage := string(cycle.Normalize(string(st.Stage)))
	switch stage {
	case "build", "check", "ship", "paused":
	default:
		stage = "none"
	}
	md := mux.Metadata{Source: "task", Set: [][2]string{{"stage", stage}}}
	if st.Ready != nil {
		md.Set = append(md.Set, [2]string{"needs_you", "ready"})
	} else {
		md.Clear = []string{"needs_you"}
	}
	return md
}

var epicTokens = mux.Metadata{Source: "task", Set: [][2]string{{"role", "epic"}}}

// VisualPlan lists the live workspaces of the epics and tasks given, epics first. Ported from visual_plan /
// visual_row (dotfiles task/visual.sh).
func (s *Service) VisualPlan(ctx context.Context, tasks []Task, epics []Epic) ([]VisualRow, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	row := func(r VisualRow, w mux.Workspace) VisualRow {
		r.WS, r.Label, r.Group = w.ID, w.Label, w.Group
		if r.NewGroup == "" {
			r.NewGroup = w.Group
		}
		for _, a := range snap.Agents {
			if a.WorkspaceID == w.ID && mux.Busy(a.Status) {
				r.Busy = append(r.Busy, first(a.Name, a.PaneID)+":"+a.Status)
			}
		}
		return r
	}
	var out []VisualRow
	for _, e := range epics {
		if w, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok {
			out = append(out, row(VisualRow{Kind: "epic", NewLabel: "controller", NewGroup: e.Short, Tokens: epicTokens, Epic: e}, w))
		}
	}
	for _, t := range tasks {
		if w, ok := board.TaskWorkspace(snap, t.ID); ok {
			out = append(out, row(VisualRow{Kind: "task", NewLabel: board.WSLabel(t.ID), NewGroup: t.Epic.Short,
				Tokens: stageTokens(t), Task: t}, w))
		}
	}
	return out, nil
}

// VisualDry is what `visual sync --dry-run` prints: each live workspace, unchanged or where it would go, its tokens
// and busy agents, then each epic group's WIP tokens. Ported from visual_sync --dry-run / visual_wip_plan.
func (s *Service) VisualDry(ctx context.Context, plan []VisualRow, epics []Epic) []string {
	mode := "tabs layout: names unchanged"
	if s.Mode(ctx) == "workspaces" {
		mode = "workspaces layout"
	}
	out := []string{"live workspaces (" + mode + "):"}
	for _, r := range plan {
		l := fmt.Sprintf("  %-4s %-5s %q [%s] unchanged", r.Kind, r.WS, r.Label, r.Group)
		if r.Label != r.NewLabel || r.Group != r.NewGroup {
			l = fmt.Sprintf("  %-4s %-5s %q [%s] → %q [%s]", r.Kind, r.WS, r.Label, r.Group, r.NewLabel, r.NewGroup)
		}
		var tok []string
		for _, kv := range r.Tokens.Set {
			tok = append(tok, kv[0]+"="+kv[1])
		}
		for _, k := range r.Tokens.Clear {
			tok = append(tok, k+"=-")
		}
		l += "  " + strings.Join(tok, " ")
		if len(r.Busy) > 0 {
			l += "  (agents " + strings.Join(r.Busy, " ") + ": label only, untouched)"
		}
		out = append(out, l)
	}
	if !s.Mux.Groups(ctx) {
		return append(out, "groups: this multiplexer has no groups (skipped)")
	}
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return out
	}
	for _, e := range epics {
		n := len(s.open(snap, e, ""))
		if _, ok := board.EpicWorkspace(snap, e.Label, e.Short); n == 0 && !ok {
			continue
		}
		set, unset := "wip", "wip_over"
		if n > s.Env.WIPLimit {
			set, unset = unset, set
		}
		out = append(out, fmt.Sprintf("  group %-10s %s=%d/%d (clears %s)", fmt.Sprintf("%q", groupNow(snap, e)), set, n,
			s.Env.WIPLimit, unset))
	}
	return out
}

// VisualSync re-reports every live workspace's tokens and every epic group's WIP; with names, in the workspaces
// layout, it also renames the workspaces and moves them to their epic's group (agents keep running: nothing is
// closed). It returns how many workspaces were renamed. Ported from visual_sync (dotfiles task/visual.sh).
func (s *Service) VisualSync(ctx context.Context, plan []VisualRow, epics []Epic, names bool) int {
	renamed := 0
	move := names && s.Mode(ctx) == "workspaces"
	for _, r := range plan {
		if move {
			if r.Label != r.NewLabel {
				if err := s.Mux.RenameWorkspace(ctx, r.WS, r.NewLabel); err != nil {
					s.Warn(fmt.Sprintf("could not rename %s (%s)", r.WS, r.Label))
				} else {
					renamed++
				}
			}
			if r.NewGroup != "" && r.Group != r.NewGroup {
				if err := s.Mux.SetGroup(ctx, r.WS, r.NewGroup); err != nil {
					s.Warn(fmt.Sprintf("could not move %s to the group %s", r.WS, r.NewGroup))
				}
			}
		}
		if s.Env.Visual {
			_ = s.Mux.Report(ctx, r.WS, r.Tokens) // display only
		}
	}
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return renamed
	}
	for _, e := range epics {
		if _, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok || len(s.open(snap, e, "")) > 0 {
			s.WIP(ctx, e)
		}
	}
	return renamed
}
