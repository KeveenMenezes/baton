package screen

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// The task's place on screen, in either layout (ported from dotfiles task/layout.sh):
//   - workspaces (the multiplexer has groups): one workspace per task, labeled "6424 x", in its epic's group, with
//     the tabs dev (the implementer, the cycle and map panels), review, test, bg and run; the epic's control
//     workspace is "controller" in the group;
//   - tabs: the epic's workspace ("SHORT · title") holds a tab per task ("6424 · x") and its "6424 · x · bg",
//     "· review", "· test" and "· run" tabs.

// Epic is the task's epic as the screen needs it.
type Epic struct {
	ID    string
	Dir   string // its folder: the control workspace's shell
	Label string // "SHORT · title": the control workspace's label in the tabs layout (and the old label)
	Short string // the short name: the group of its workspaces
}

// Card is a task with what the life cycle reads of its note besides its fields.
type Card struct {
	Task
	Done bool          // done upstream (status done): autopark parks it whatever its idle time
	Idle time.Duration // since the last write of its note or of a role's transcript
	Next string        // the first line of Next step ("": none written)
}

// Desk is what the life cycle reads and runs beyond the screen: the store and the commands, through the CLI.
type Desk interface {
	// Tasks lists the epic's open tasks (status active or done).
	Tasks(e Epic) []Card
	// Card reads one task.
	Card(t Task) Card
	// Cmd is the command line that runs this program with args in a pane (the panels), valid in any shell.
	Cmd(args ...string) string
	// HasMap says whether the task's change map has a node (the map panel is optional).
	HasMap(t Task) bool
	// Refresh rewrites the epic's generated block (a task parked).
	Refresh(e Epic)
	// Exit is what the exit effect does for done and discarded: offer task close (yes: no question, only how to
	// close it). Ported from cycle_exit (dotfiles task/cycle.sh).
	Exit(ctx context.Context, t Task, stage string, yes bool) error
	// EpicLog adds a line to the epic note's Log.
	EpicLog(e Epic, text string)
	// LooseEpic puts a task without an epic in the loose epic ("Tasks without an epic", made when missing) and
	// writes it to the task's front matter. Ported from loose_epic (dotfiles task/epic.sh).
	LooseEpic(t Task) (Epic, error)
}

// Place is something on screen that belongs to a task: its own workspace, or a tab of its epic's workspace.
type Place struct {
	Kind string // "workspace" | "tab"
	ID   string
}

// ErrNotOpen is the error of a task that has nothing on screen.
var ErrNotOpen = errors.New("not on screen")

// Refused is a park the task's panes do not allow (an agent working or blocked; a process, without force).
type Refused struct{ Msg string }

func (r Refused) Error() string { return r.Msg }

func (s *Service) info(m string) {
	if s.Info != nil {
		s.Info(m)
	}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Mode is the layout in use: "workspaces" when the multiplexer groups workspaces (and TASK_LAYOUT is not tabs),
// else "tabs". Ported from layout_mode (dotfiles task/layout.sh).
func (s *Service) Mode(ctx context.Context) string {
	if s.Env.Layout != "tabs" && s.Mux.Groups(ctx) {
		return "workspaces"
	}
	return "tabs"
}

// Dur is a duration the bash way: 3d (from two days up), 5h, 12m. Ported from dur (dotfiles task/layout.sh).
func Dur(d time.Duration) string {
	sec := int64(d / time.Second)
	switch {
	case sec >= 172800:
		return fmt.Sprintf("%dd", sec/86400)
	case sec >= 3600:
		return fmt.Sprintf("%dh", sec/3600)
	}
	return fmt.Sprintf("%dm", sec/60)
}

// live is where a task is in snap: its main tab ("dev", else the first one) in its own workspace, or its tab in
// the epic's workspace; ok false when it is not on screen. Ported from task_live (dotfiles task/layout.sh).
func live(snap mux.Snapshot, t Task) (ws, tab string, own, ok bool) {
	if w, found := board.TaskWorkspace(snap, t.ID); found {
		for _, tb := range snap.Tabs {
			if tb.WorkspaceID != w.ID {
				continue
			}
			if tab == "" || tb.Label == "dev" {
				tab = tb.ID
			}
			if tb.Label == "dev" {
				break
			}
		}
		return w.ID, tab, true, true
	}
	if t.Epic.ID == "" {
		return "", "", false, false
	}
	ew, found := board.EpicWorkspace(snap, t.Epic.Label, t.Epic.Short)
	if !found {
		return "", "", false, false
	}
	if tb, found := tabIn(snap, ew.ID, board.Label(t.ID)); found {
		return ew.ID, tb, false, true
	}
	return "", "", false, false
}

func tabIn(snap mux.Snapshot, ws, label string) (string, bool) {
	for _, tb := range snap.Tabs {
		if tb.WorkspaceID == ws && tb.Label == label {
			return tb.ID, true
		}
	}
	return "", false
}

// Live is where the task is on screen (ErrNotOpen when nowhere; the multiplexer's error when it does not answer).
func (s *Service) Live(ctx context.Context, t Task) (ws, tab string, own bool, err error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", "", false, err
	}
	ws, tab, own, ok := live(snap, t)
	if !ok {
		return "", "", false, ErrNotOpen
	}
	return ws, tab, own, nil
}

// places is everything on screen that belongs to the task. Ported from task_places (dotfiles task/layout.sh).
func places(snap mux.Snapshot, t Task) []Place {
	var ps []Place
	if w, ok := board.TaskWorkspace(snap, t.ID); ok {
		ps = append(ps, Place{"workspace", w.ID})
	}
	if t.Epic.ID == "" {
		return ps
	}
	ew, ok := board.EpicWorkspace(snap, t.Epic.Label, t.Epic.Short)
	if !ok {
		return ps
	}
	l := board.Label(t.ID)
	for _, name := range []string{l, l + " · bg", l + " · review", l + " · test", l + " · run"} {
		if tb, ok := tabIn(snap, ew.ID, name); ok {
			ps = append(ps, Place{"tab", tb})
		}
	}
	return ps
}

// Places is everything on screen that belongs to the task.
func (s *Service) Places(ctx context.Context, t Task) ([]Place, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return places(snap, t), nil
}

// panes lists the panes of the places. Ported from task_panes (dotfiles task/layout.sh).
func (s *Service) panes(ctx context.Context, snap mux.Snapshot, ps []Place) (out []mux.Pane, failed error) {
	for _, p := range ps {
		ws, tab := p.ID, ""
		if p.Kind == "tab" {
			tab = p.ID
			for _, tb := range snap.Tabs {
				if tb.ID == p.ID {
					ws = tb.WorkspaceID
				}
			}
		}
		panes, err := s.Mux.Panes(ctx, ws)
		if err != nil {
			failed = err
			continue
		}
		for _, pn := range panes {
			if tab == "" || pn.TabID == tab {
				out = append(out, pn)
			}
		}
	}
	return out, failed
}

// taskRoles are a task's roles (TASK_ROLES in dotfiles task/lib.sh).
var taskRoles = []model.Role{model.RoleImplementer, model.RoleReviewer, model.RoleTester}

// Busy lists the reasons not to close the task's screen, one each: "agent: …" (a role's agent, or an agent in one
// of its panes, working or blocked: never closed) and, unless agentsOnly, "proc: …" (a pane running something
// besides its shell). The self pane (the command's own) never counts, nor the cycle and map panels.
// An error when the multiplexer does not answer: nobody knows then, and the caller must not take it for idle.
// Ported from task_busy (dotfiles task/layout.sh).
func (s *Service) Busy(ctx context.Context, t Task, agentsOnly bool, self string) ([]string, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	return s.busy(ctx, snap, t, agentsOnly, self), nil
}

func (s *Service) busy(ctx context.Context, snap mux.Snapshot, t Task, agentsOnly bool, self string) []string {
	var out []string
	for _, r := range taskRoles {
		u := t.Notes.Field("session_" + string(r))
		if u == "" {
			continue
		}
		for _, a := range snap.Agents {
			if a.Session == u && (self == "" || a.PaneID != self) {
				if mux.Busy(a.Status) {
					out = append(out, fmt.Sprintf("agent: %s is %s", r, a.Status))
				}
				break
			}
		}
	}
	agents := map[string]mux.Agent{}
	for _, a := range snap.Agents {
		agents[a.PaneID] = a
	}
	panes, err := s.panes(ctx, snap, places(snap, t))
	if err != nil { // fails closed too: an agent may work in a pane nobody can list
		out = append(out, fmt.Sprintf("agent: unknown, the panes cannot be read (%v)", err))
	}
	for _, p := range panes {
		if self != "" && p.ID == self || p.Label == "cycle" || p.Label == "map" {
			continue
		}
		if a, ok := agents[p.ID]; ok {
			if mux.Busy(a.Status) {
				out = append(out, fmt.Sprintf("agent: pane %s (%s) is %s", p.ID, first(p.Label, a.Name), a.Status))
			}
			continue
		}
		if agentsOnly {
			continue
		}
		procs, err := s.Mux.Foreground(ctx, p.ID)
		if err != nil {
			// fails closed, as shell_only did: a pane whose processes cannot be read may run a server, a test or
			// an editor, so it counts (park --force still closes it)
			out = append(out, fmt.Sprintf("proc: pane %s (%s) runs unknown processes (%v)", p.ID, first(p.Label, "no label"), err))
			continue
		}
		if mux.ShellOnly(procs) {
			continue
		}
		out = append(out, fmt.Sprintf("proc: pane %s (%s) runs %s", p.ID, first(p.Label, "no label"), strings.Join(uniq(procs), ", ")))
	}
	return out
}

func first(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func uniq(ss []string) []string {
	m := map[string]bool{}
	var out []string
	for _, s := range ss {
		if !m[s] {
			m[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}

// groupNow is the group the epic's new workspaces go to: the live control workspace's group, else its short name.
// Ported from epic_group_now (dotfiles task/epic.sh).
func groupNow(snap mux.Snapshot, e Epic) string {
	if w, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok && w.Group != "" {
		return w.Group
	}
	return first(e.Short, e.Label)
}

// EpicUp is the epic's control workspace, made when missing ("controller" in the epic's group in the workspaces
// layout, "SHORT · title" in the tabs layout), with its "control" tab and its pane labeled controller.
// Ported from epic_workspace (dotfiles task/epic.sh); the hub pane is the TUI's.
func (s *Service) EpicUp(ctx context.Context, e Epic) (string, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	ws := ""
	if w, ok := board.EpicWorkspace(snap, e.Label, e.Short); ok {
		ws = w.ID
	} else {
		label, group := e.Label, ""
		if s.Mode(ctx) == "workspaces" {
			label, group = "controller", first(e.Short, e.Label)
		}
		var tab, pane string
		if ws, tab, pane, err = s.Mux.CreateWorkspace(ctx, e.Dir, label, group); err != nil {
			return "", fmt.Errorf("the multiplexer did not create the epic's workspace: %w", err)
		}
		_ = s.Mux.RenameTab(ctx, tab, "control")
		_ = s.Mux.RenamePane(ctx, pane, "controller")
		s.info("workspace: " + label)
	}
	if s.Env.Visual { // role=epic: the sidebar marks the controller (visual_report_epic)
		_ = s.Mux.Report(ctx, ws, mux.Metadata{Source: "task", Set: [][2]string{{"role", "epic"}}})
	}
	return ws, nil
}

// Up is the task's main tab, made when missing: its own workspace (dev tab) or its tab in the epic's workspace,
// the implementer's pane labeled, the cycle and map panels (unless panels = false), the stage tokens, the epic's WIP; a task
// brought back up is unparked. Ported from task_up (dotfiles task/layout.sh).
func (s *Service) Up(ctx context.Context, t Task) (ws, tab string, err error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", "", err
	}
	if ws, tab, _, ok := live(snap, t); ok {
		return ws, tab, nil
	}
	// as task_up: a task without an epic goes to the loose one, as does one whose epic: names an epic whose note is
	// gone (task_epic_of is empty then, and fm_set overwrites the field)
	if t.Epic.ID == "" && s.Desk != nil {
		if t.Epic, err = s.Desk.LooseEpic(t); err != nil {
			return "", "", fmt.Errorf("%s has no epic: %w", t.ID, err)
		}
	}
	s.wipCheck(ctx, snap, t)
	var pane string
	if s.Mode(ctx) == "workspaces" {
		if ws, tab, pane, err = s.Mux.CreateWorkspace(ctx, t.Dir, board.WSLabel(t.ID), groupNow(snap, t.Epic)); err != nil {
			return "", "", fmt.Errorf("the multiplexer did not create the task's workspace: %w", err)
		}
		_ = s.Mux.RenameTab(ctx, tab, "dev")
	} else {
		if t.Epic.ID == "" {
			return "", "", fmt.Errorf("%s has no epic: the tabs layout puts it in its epic's workspace", t.ID)
		}
		if ws, err = s.EpicUp(ctx, t.Epic); err != nil {
			return "", "", err
		}
		if tab, pane, err = s.Mux.CreateTab(ctx, ws, t.Dir, board.Label(t.ID)); err != nil {
			return "", "", fmt.Errorf("the multiplexer did not create the task's tab: %w", err)
		}
	}
	_ = s.Mux.RenamePane(ctx, pane, string(model.RoleImplementer))
	s.Panels(ctx, t, pane, false)
	s.relabel(ctx, t)
	s.WIP(ctx, t.Epic)
	s.unpark(t)
	return ws, tab, nil
}

// unpark clears the parked mark of a task back on screen. Ported from unpark (dotfiles task/layout.sh).
func (s *Service) unpark(t Task) {
	if t.Notes.Field("parked") == "" {
		return
	}
	if err := t.Notes.DelField("parked"); err != nil {
		s.Warn("could not unpark " + t.ID + ": " + err.Error())
		return
	}
	t.Notes.Log("brought back up (unparked)")
}

// The cycle and map panels' share of the tab (cycle.sh): the implementer keeps 45% of the width (the map's chart
// needs ~86 columns); the cycle panel keeps 38% of the right column, the map gets the rest.
const (
	splitRight = 0.45
	splitDown  = 0.38
)

// Panels opens the cycle panel right of the implementer's pane and, when the task has a change map, the map panel
// under it; not with panels = false (TASK_CYCLE=0) unless forced (task panels). Ported from cycle_panels_up (dotfiles task/cycle.sh).
func (s *Service) Panels(ctx context.Context, t Task, pane string, force bool) {
	if !s.Env.Panels && !force || s.Desk == nil {
		return
	}
	cp, err := s.Mux.Split(ctx, pane, "right", t.Dir, splitRight)
	if err != nil {
		s.Warn("could not open the cycle panel")
		return
	}
	_ = s.Mux.RenamePane(ctx, cp, "cycle")
	if err := s.Mux.Run(ctx, cp, s.Desk.Cmd("cycle", t.ID, "--watch")); err != nil {
		s.Warn("could not start the cycle panel")
	}
	if s.Desk.HasMap(t) {
		s.mapUnder(ctx, t, cp)
	}
	_ = s.Mux.Focus(ctx, mux.Focus{Agent: pane})
}

// mapUnder opens the map panel under the cycle panel. Ported from cycle_map_under (dotfiles task/cycle.sh).
func (s *Service) mapUnder(ctx context.Context, t Task, cp string) {
	mp, err := s.Mux.Split(ctx, cp, "down", t.Dir, splitDown)
	if err != nil {
		s.Warn("could not open the map panel")
		return
	}
	_ = s.Mux.RenamePane(ctx, mp, "map")
	if err := s.Mux.Run(ctx, mp, s.Desk.Cmd("map", t.ID, "render", "--watch")); err != nil {
		s.Warn("could not start the map panel")
	}
}

// mapPane is the map-pane effect: the task's first map node on a tab with the cycle panel brings the map panel
// under it. Ported from cycle_map_pane_if_needed (dotfiles task/cycle.sh).
func (s *Service) mapPane(ctx context.Context, t Task) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return
	}
	ws, tab, _, ok := live(snap, t)
	if !ok {
		return
	}
	panes, err := s.Mux.Panes(ctx, ws)
	if err != nil {
		return
	}
	cp := ""
	for _, p := range panes {
		if p.TabID != tab {
			continue
		}
		switch p.Label {
		case "map":
			return
		case "cycle":
			cp = p.ID
		}
	}
	if cp != "" {
		s.mapUnder(ctx, t, cp)
	}
}

// open is the epic's tasks on screen in snap, but t.
func (s *Service) open(snap mux.Snapshot, e Epic, but string) []Card {
	if s.Desk == nil || e.ID == "" {
		return nil
	}
	var out []Card
	for _, c := range s.Desk.Tasks(e) {
		if c.ID == but {
			continue
		}
		if _, _, _, ok := live(snap, c.Task); ok {
			out = append(out, c)
		}
	}
	return out
}

// wipCheck warns (never refuses) when the epic already has WIPLimit tasks open, naming the idlest one without a
// working agent. Ported from wip_check (dotfiles task/layout.sh).
func (s *Service) wipCheck(ctx context.Context, snap mux.Snapshot, t Task) {
	open := s.open(snap, t.Epic, t.ID)
	if s.Env.WIPLimit <= 0 || len(open) < s.Env.WIPLimit {
		return
	}
	var ids []string
	var best *Card
	for i := range open {
		ids = append(ids, open[i].ID)
		if len(s.busy(ctx, snap, open[i].Task, true, "")) > 0 {
			continue
		}
		if best == nil || open[i].Idle > best.Idle {
			best = &open[i]
		}
	}
	s.Warn(fmt.Sprintf("%s: %d tasks already open (WIP limit %d: %s); opening %s anyway", first(t.Epic.Label, t.Epic.ID),
		len(open), s.Env.WIPLimit, strings.Join(ids, " "), t.ID))
	if best != nil {
		s.Warn(fmt.Sprintf("  park one? %s park %s (idle %s)", s.prog(), best.ID, Dur(best.Idle)))
	} else {
		s.Warn("  all of them have an agent working or blocked")
	}
}

// WIP reports the epic's open tasks to its group ("wip=2/3", "wip_over=4/3"). Ported from visual_wip
// (dotfiles task/visual.sh).
func (s *Service) WIP(ctx context.Context, e Epic) {
	if !s.Env.Visual || e.ID == "" || !s.Mux.Groups(ctx) {
		return
	}
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return
	}
	n := len(s.open(snap, e, ""))
	v := fmt.Sprintf("%d/%d", n, s.Env.WIPLimit)
	md := mux.Metadata{Source: "task", Set: [][2]string{{"wip", v}}, Clear: []string{"wip_over"}}
	if n > s.Env.WIPLimit {
		md = mux.Metadata{Source: "task", Set: [][2]string{{"wip_over", v}}, Clear: []string{"wip"}}
	}
	_ = s.Mux.ReportGroup(ctx, groupNow(snap, e), md) // display only
}

// Open brings the task up and, with agent, its implementer (the same session: resumed when the runtime has its
// transcript); focus brings it to the front. With a multiplexer that shows nothing, the implementer's command is
// printed, and the task is unparked all the same (Up does it on a screen). It returns the implementer's name (""
// without agent). Ported from cmd_open (dotfiles bin/task).
func (s *Service) Open(ctx context.Context, t Task, agent, focus bool) (string, error) {
	if mux.IsHeadless(s.Mux) {
		s.unpark(t)
		if !agent {
			return "", nil
		}
		return s.roleUp(ctx, t, placement{headless: true}, model.RoleImplementer, false)
	}
	ws, tab, err := s.Up(ctx, t)
	if err != nil {
		return "", err
	}
	if focus {
		_ = s.Mux.Focus(ctx, mux.Focus{Workspace: ws, Tab: tab})
	}
	if !agent {
		return "", nil
	}
	p, err := s.place(ctx, t)
	if err != nil {
		return "", err
	}
	return s.roleUp(ctx, t, p, model.RoleImplementer, false)
}

// Park closes the task's screen and marks it parked, keeping its sessions (task open brings them back): refused
// when an agent is working or blocked, and when a pane runs something besides its shell unless force.
// Ported from park_task (dotfiles task/layout.sh).
func (s *Service) Park(ctx context.Context, t Task, reason string, force bool) error {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil && !mux.IsHeadless(s.Mux) {
		return err
	}
	var agents, procs []string
	for _, b := range s.busy(ctx, snap, t, false, "") {
		if r, ok := strings.CutPrefix(b, "agent: "); ok {
			agents = append(agents, r)
		} else {
			procs = append(procs, strings.TrimPrefix(b, "proc: "))
		}
	}
	if len(agents) > 0 {
		return Refused{fmt.Sprintf("%s not parked: %s (a working or blocked agent is never closed)", t.ID, strings.Join(agents, ";"))}
	}
	if len(procs) > 0 && !force {
		return Refused{fmt.Sprintf("%s not parked: %s (%s park --force closes them)", t.ID, strings.Join(procs, ";"), s.prog())}
	}
	if s.Desk != nil && s.Desk.Card(t).Next == "" {
		s.Warn(t.ID + " has no Next step in its note; write one so the next session knows where to start")
	}
	closed := false
	for _, p := range places(snap, t) {
		if s.closePlace(ctx, p) == nil {
			closed = true
		}
	}
	if t.Notes.Field("parked") == "" || closed {
		if err := t.Notes.SetField("parked", s.now().Format("2006-01-02 15:04")); err != nil {
			return err
		}
		t.Notes.Log("parked: " + reason)
	}
	if s.Desk != nil {
		s.Desk.Refresh(t.Epic)
	}
	s.WIP(ctx, t.Epic)
	s.info(fmt.Sprintf("parked %s (%s); %s open %s brings it back with the same sessions", t.ID, reason, s.prog(), t.ID))
	return nil
}

func (s *Service) closePlace(ctx context.Context, p Place) error {
	if p.Kind == "workspace" {
		return s.Mux.CloseWorkspace(ctx, p.ID)
	}
	return s.Mux.CloseTab(ctx, p.ID)
}

// Autopark parks the epic's open tasks that are done upstream or idle for ParkHours, with a Next step and nothing
// working; dry only lists them ("would park <id> (<reason>)"). It returns those lines and how many were parked.
// Ported from autopark_epic (dotfiles task/layout.sh).
func (s *Service) Autopark(ctx context.Context, e Epic, dry bool) ([]string, int) {
	if s.Desk == nil {
		return nil, 0
	}
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return nil, 0
	}
	var lines []string
	n := 0
	for _, c := range s.Desk.Tasks(e) {
		if _, _, _, ok := live(snap, c.Task); !ok {
			continue
		}
		reason := "done upstream"
		if !c.Done {
			if c.Idle < time.Duration(s.Env.ParkHours)*time.Hour {
				continue
			}
			if c.Next == "" {
				s.Warn(fmt.Sprintf("%s: idle %s but its note has no Next step; not parked", c.ID, Dur(c.Idle)))
				continue
			}
			reason = "idle " + Dur(c.Idle)
		}
		if busy := s.busy(ctx, snap, c.Task, false, ""); len(busy) > 0 {
			for i, b := range busy {
				busy[i] = strings.TrimPrefix(strings.TrimPrefix(b, "agent: "), "proc: ")
			}
			s.info(fmt.Sprintf("%s kept (%s): %s", c.ID, reason, strings.Join(busy, ";")))
			continue
		}
		if dry {
			lines = append(lines, fmt.Sprintf("would park %s (%s)", c.ID, reason))
			continue
		}
		if err := s.Park(ctx, c.Task, "auto, "+reason, false); err != nil {
			s.Warn(err.Error())
			continue
		}
		n++
		if snap, err = s.Mux.Snapshot(ctx); err != nil {
			break
		}
	}
	if n > 0 {
		s.info(fmt.Sprintf("%s: %d task(s) parked", first(e.Label, e.ID), n))
	}
	return lines, n
}

// ClosePlaces closes the places but the one holding the self pane, which it returns (nil when none): closing it would
// end this process mid-call, so the caller closes it from a detached one (ClosePlace).
// Ported from close_places (dotfiles bin/task).
func (s *Service) ClosePlaces(ctx context.Context, ps []Place, self string) *Place {
	var meWS, meTab string
	if self != "" {
		if p, err := s.Mux.Pane(ctx, self); err == nil {
			meWS, meTab = p.WorkspaceID, p.TabID
		}
	}
	var own *Place
	for i, p := range ps {
		if p.Kind == "workspace" && p.ID == meWS || p.Kind == "tab" && p.ID == meTab {
			own = &ps[i]
			continue
		}
		_ = s.closePlace(ctx, p)
	}
	return own
}

// ClosePlace closes one workspace or tab.
func (s *Service) ClosePlace(ctx context.Context, p Place) error { return s.closePlace(ctx, p) }

// Bg is the root pane of the task's bg tab ("bg" in its own workspace, "<label> · bg" in the epic's), made when
// missing; ErrNotOpen when the task is not on screen. Ported from task_bg (dotfiles task/layout.sh).
func (s *Service) Bg(ctx context.Context, t Task) (string, error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	ws, _, own, ok := live(snap, t)
	if !ok {
		return "", ErrNotOpen
	}
	name := "bg"
	if !own {
		name = board.Label(t.ID) + " · bg"
	}
	tab, found := tabIn(snap, ws, name)
	if !found {
		_, pane, err := s.Mux.CreateTab(ctx, ws, t.Dir, name)
		if err != nil {
			return "", err
		}
		_ = s.Mux.RenamePane(ctx, pane, "bg")
		return pane, nil
	}
	panes, err := s.Mux.Panes(ctx, ws)
	if err != nil {
		return "", err
	}
	root := ""
	for _, p := range panes {
		if p.TabID != tab {
			continue
		}
		if p.Label == "bg" {
			return p.ID, nil
		}
		if root == "" {
			root = p.ID
		}
	}
	return root, nil
}

// RunTab is the workspace and the label of the task's run tab ("run" in its own workspace, "<label> · run" in the
// epic's), for the run-panes skill (it makes the tab). Ported from cmd_run_tab (dotfiles task/layout.sh).
func (s *Service) RunTab(ctx context.Context, t Task) (ws, label string, err error) {
	snap, err := s.Mux.Snapshot(ctx)
	if err != nil {
		return "", "", err
	}
	ws, _, own, ok := live(snap, t)
	if !ok {
		return "", "", ErrNotOpen
	}
	if own {
		return ws, "run", nil
	}
	return ws, board.Label(t.ID) + " · run", nil
}

// Agent finds or starts the role's agent of the task (opening the task when it is not on screen) and returns its
// name. Ported from cmd_agent / role_up (dotfiles task/epic.sh), for the task roles.
func (s *Service) Agent(ctx context.Context, t Task, r model.Role, focus bool) (string, error) {
	p, err := s.place(ctx, t)
	if err != nil {
		return "", err
	}
	if p.down {
		return "", fmt.Errorf("the multiplexer did not answer")
	}
	return s.roleUp(ctx, t, p, r, focus)
}

// PanelsUp adds the cycle and map panels beside a live task's implementer, never touching a working or blocked
// one; rearrange instead moves an older map panel (full width at the bottom) under the cycle panel. It returns
// the line to print. Ported from cmd_panels (dotfiles task/cycle.sh).
func (s *Service) PanelsUp(ctx context.Context, t Task, rearrange bool) (string, error) {
	label := board.Label(t.ID)
	ws, tab, _, err := s.Live(ctx, t)
	if err != nil {
		return "", fmt.Errorf("%s is not on screen (%s open %s brings it up, with the panels)", label, s.prog(), t.ID)
	}
	panes, err := s.Mux.Panes(ctx, ws)
	if err != nil {
		return "", err
	}
	byLabel := map[string]mux.Pane{}
	var root *mux.Pane
	for i, p := range panes {
		if p.TabID != tab {
			continue
		}
		if root == nil {
			root = &panes[i]
		}
		if _, ok := byLabel[p.Label]; !ok && p.Label != "" {
			byLabel[p.Label] = p
		}
	}
	cp, hasCycle := byLabel["cycle"]
	mp, hasMap := byLabel["map"]
	if rearrange {
		if !hasCycle {
			return "", fmt.Errorf("%s has no cycle panel (%s panels %s adds both)", label, s.prog(), t.ID)
		}
		if hasMap {
			if err := s.Mux.ClosePane(ctx, mp.ID); err != nil {
				return "", fmt.Errorf("could not close the map panel %s", mp.ID)
			}
		}
		if s.Desk == nil || !s.Desk.HasMap(t) {
			return label + ": no map (it is optional): the cycle panel takes the column", nil
		}
		s.mapUnder(ctx, t, cp.ID)
		return label + ": the map is now under the cycle panel", nil
	}
	if hasCycle || hasMap {
		return label + " already has its panels", nil
	}
	impl, ok := byLabel[string(model.RoleImplementer)]
	if !ok {
		if root == nil {
			return "", fmt.Errorf("no pane in tab %s", tab)
		}
		impl = *root
	}
	if mux.Busy(impl.AgentStatus) {
		return "", fmt.Errorf("%s: the implementer is %s; try again when it is idle", label, impl.AgentStatus)
	}
	s.Panels(ctx, t, impl.ID, true)
	s.relabel(ctx, t)
	if s.Desk != nil && s.Desk.HasMap(t) {
		return label + ": cycle and map panels added", nil
	}
	return label + ": cycle panel added (no change map: the map panel comes with its first node)", nil
}
