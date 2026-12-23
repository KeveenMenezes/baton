// Package screen runs the cycle's effects on the multiplexer: what a stage change, a proposal or an approval does
// on screen (the workspace's stage tokens, the ready notification, the role agents parked, started and briefed).
// It joins the cycle (what to do), the mux port (where) and the agent runtime (how a role starts). An effect that
// needs the task opened on screen, closed or parked goes through the Desk (the life-cycle commands); without one
// (tests) it is handed back, with every effect after it, to the caller (ADR 0005).
package screen

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/board"
	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// Notes is what the effects read and write in a task's notes (the store, through the CLI).
type Notes interface {
	Field(key string) string // a TASK.md front-matter field, read now
	SetField(key, value string) error
	DelField(key string) error
	Log(line string)                       // a Log line (the Next step block follows)
	SessionExists(uuid string) bool        // the agent runtime has a transcript for that session
	Cycle() cycle.Snapshot                 // the cycle files, read now
	ReviewWaits(on bool) bool              // a fresh review waits for the running reviewer (true: it did not before)
	SetEnvBlocked(problems []string) error // the state's env_blocked (empty: the tester may start)
	Heads() string                         // the worktrees' commits now, "<repo>@<sha> …"
	SetReviewing(heads string) error       // the commits the reviewer was given ("": no reviewer has any)
}

// Task is the task the effects are for.
type Task struct {
	ID      string
	Dir     string // the code folder: the agents' working folder
	NoteDir string // the note's folder: Dir in the old layout, the vault's otherwise (ADR 0007)
	Notes   Notes
	Epic    Epic // its epic (ID "": none); the tabs layout puts the task in the epic's workspace
}

// Service runs effects. Warn prints a warning the bash way; NewID makes a session id; Sleep waits between the
// retries of an agent start (nil: time.Sleep).
type Service struct {
	Mux     mux.Mux
	Runtime agent.Runtime
	Env     config.Screen
	Roles   bool // the role effects run (TASK_CYCLE_ROLES is not 0)
	Warn    func(string)
	NewID   func() string
	Sleep   func(time.Duration)
	Prog    string // the command name the Log's hints carry ("task" from the bash; "": baton)
	// Preflight is what only the user can fix before the tester starts, one line each (nil: nothing to check).
	Preflight func(ctx context.Context, t Task) []string
	// Desk is the store and the commands the life cycle needs (open, park, the panels); nil: the effects that
	// would open, park or close a task go back to the caller.
	Desk Desk
	Info func(string)     // an info line the bash way (nil: dropped)
	Now  func() time.Time // the clock of the parked mark (nil: time.Now)
}

// errHandBack: the effect needs what this Service is not wired for (a Desk); it and every effect after it go back
// to the caller.
var errHandBack = errors.New("hand back")

// handBackAs: the effect did its part, and what is left of it goes back as another effect (the tester's briefing
// after the preflight passed: the bash would run the preflight again).
type handBackAs struct{ rest cycle.Effect }

func (h handBackAs) Error() string   { return "hand back as " + strings.Join(h.rest, " ") }
func (handBackAs) Is(err error) bool { return err == errHandBack }

// Run runs the effects it can, in order, and returns the rest: the first one it cannot run (no Desk wired, an
// unknown kind) and everything after it, so the order holds; all of them with BATON_EFFECTS_ONLY=1.
func (s *Service) Run(ctx context.Context, t Task, effects []cycle.Effect) []cycle.Effect {
	if s.Env.Record {
		return effects
	}
	for i, e := range effects {
		if len(e) == 0 {
			continue
		}
		if err := s.run(ctx, t, e[0], e[1:]); errors.Is(err, errHandBack) {
			var h handBackAs
			if errors.As(err, &h) {
				return append([]cycle.Effect{h.rest}, effects[i+1:]...)
			}
			return effects[i:]
		}
	}
	return nil
}

func arg(a []string, i int) string {
	if i < len(a) {
		return a[i]
	}
	return ""
}

func (s *Service) run(ctx context.Context, t Task, kind string, a []string) error {
	switch kind {
	case "relabel":
		s.relabel(ctx, t)
	case "notify-ready":
		s.notifyReady(ctx, t, arg(a, 0), arg(a, 1))
	case "say-implementer":
		s.sayImplementer(ctx, t, arg(a, 0))
	case "park-role":
		s.parkRole(ctx, t, model.Role(arg(a, 0)))
	case "brief":
		if !s.Roles {
			return nil
		}
		return s.brief(ctx, t, model.Role(arg(a, 0)), arg(a, 1))
	case "roles":
		return s.roles(ctx, t, model.Stage(arg(a, 0)), model.Stage(arg(a, 1)))
	case "exit":
		return s.exit(ctx, t, arg(a, 0), arg(a, 1) == "1")
	case "start-tester":
		return s.startTester(ctx, t)
	case "map-pane":
		if s.Desk == nil {
			return errHandBack
		}
		s.mapPane(ctx, t)
	default: // an unknown kind: the caller's
		return errHandBack
	}
	return nil
}

// exit: done and discarded close the task (the Desk, which asks only about unmerged code and never with yes); paused
// parks it.
// Ported from cycle_exit (dotfiles task/cycle.sh).
func (s *Service) exit(ctx context.Context, t Task, stage string, yes bool) error {
	switch stage {
	case "done", "discarded", "paused":
	default:
		return nil // not an exit stage: cycle_exit does nothing
	}
	if s.Desk == nil {
		return errHandBack
	}
	if stage == "paused" {
		if mux.IsHeadless(s.Mux) {
			return nil
		}
		if err := s.Park(ctx, t, "paused", false); err != nil {
			s.Warn(err.Error())
			s.Warn(fmt.Sprintf("not parked: %s park %s when its agents are idle", s.prog(), t.ID))
		}
		return nil
	}
	if err := s.Desk.Exit(ctx, t, stage, yes); err != nil {
		s.Warn(err.Error())
	}
	return nil
}

func (s *Service) prog() string {
	if s.Prog != "" {
		return s.Prog
	}
	return "baton"
}

// startTester: the preflight first; what only the user can fix is kept (blocked: env, `task preflight` when fixed)
// and the tester waits; otherwise the tester is briefed for the test.
// Ported from cycle_start_tester (dotfiles task/cycle.sh).
func (s *Service) startTester(ctx context.Context, t Task) error {
	var problems []string
	if s.Preflight != nil {
		problems = s.Preflight(ctx, t)
	}
	was := t.Notes.Cycle().State.EnvBlocked
	var back error
	if len(problems) == 0 && s.Roles {
		// env_blocked is emptied only after the tester has its briefing: a start that failed keeps it waiting, and
		// baton watch tries again
		if err := s.brief(ctx, t, model.RoleTester, "test"); errors.Is(err, errHandBack) {
			back = handBackAs{cycle.Effect{"brief", string(model.RoleTester), "test"}}
		} else if err != nil {
			problems = []string{err.Error()}
		}
	}
	if err := t.Notes.SetEnvBlocked(problems); err != nil {
		s.Warn("could not write the preflight of " + t.ID + ": " + err.Error())
	}
	if len(problems) > 0 {
		if !slices.Equal(was, problems) { // baton watch asks again on every tick
			t.Notes.Log(fmt.Sprintf("check: blocked: env — %s (the tester starts when it is fixed)", strings.Join(problems, ";")))
		}
	}
	return back
}

// Relabel is relabel for `visual report`.
func (s *Service) Relabel(ctx context.Context, t Task) { s.relabel(ctx, t) }

// relabel: the task's own workspace reports its stage and needs_you tokens (nothing when it has none).
// Ported from cycle_relabel / visual_report (dotfiles task/cycle.sh, task/visual.sh).
func (s *Service) relabel(ctx context.Context, t Task) {
	if !s.Env.Visual {
		return
	}
	snap, _ := s.Mux.Snapshot(ctx)
	w, ok := board.TaskWorkspace(snap, t.ID)
	if !ok {
		return
	}
	md := stageTokens(t)
	_ = s.Mux.Report(ctx, w.ID, md) // display only: a failure changes nothing (the bash `|| true`)
}

// notifyReady: a notification when the task proposes a stage ("8880 ready: check"; a plan: "ready: plan").
// Ported from visual_notify_ready (dotfiles task/visual.sh).
func (s *Service) notifyReady(ctx context.Context, t Task, next, kind string) {
	if !s.Env.Notify {
		return
	}
	ws := board.WSLabel(t.ID)
	short, _, _ := strings.Cut(ws, " ")
	if kind == "plan" {
		next = "plan"
	}
	_ = s.Mux.Notify(ctx, short+" ready: "+next, ws+" — y in its cycle panel or hub", "request")
}

func (s *Service) name(t Task, r model.Role) string {
	return agent.TaskName(t.ID, t.Notes.Field("ticket"), r)
}

// sayImplementer prompts the implementer when it runs. Ported from cycle_say_implementer (dotfiles task/cycle.sh).
func (s *Service) sayImplementer(ctx context.Context, t Task, msg string) {
	if !s.Roles {
		return
	}
	name := s.name(t, model.RoleImplementer)
	if _, ok, err := s.Mux.Agent(ctx, name); err == nil && ok {
		_ = s.Mux.Prompt(ctx, name, msg)
	}
}

// agentOf finds the live agent running a session.
func (s *Service) agentOf(ctx context.Context, session string) (mux.Agent, bool) {
	if session == "" {
		return mux.Agent{}, false
	}
	snap, _ := s.Mux.Snapshot(ctx)
	for _, a := range snap.Agents {
		if a.Session == session {
			return a, true
		}
	}
	return mux.Agent{}, false
}

// statusOf is the agent's status as its pane shows it now; without a pane to read (none) the snapshot's.
func (s *Service) statusOf(ctx context.Context, a mux.Agent) string {
	p, err := s.Mux.Pane(ctx, a.PaneID)
	if err != nil {
		return a.Status
	}
	return p.AgentStatus
}

// parkRole closes the role's pane when its agent is idle; the session stays, resumable.
// Ported from cycle_park_role (dotfiles task/cycle.sh).
func (s *Service) parkRole(ctx context.Context, t Task, r model.Role) {
	a, ok := s.agentOf(ctx, t.Notes.Field("session_"+string(r)))
	if !ok {
		return
	}
	if st := s.statusOf(ctx, a); mux.Busy(st) {
		s.Warn(fmt.Sprintf("the %s of %s is %s: left as it is", r, t.ID, st))
		return
	}
	if s.Mux.ClosePane(ctx, a.PaneID) == nil {
		t.Notes.Log(fmt.Sprintf("cycle: %s parked (session kept)", r))
	}
}

// roles: the role of the new stage gets its briefing (started if needed; a fresh reviewer for each check); leaving
// the check parks the reviewer and the tester. check → check is a fresh review of new commits: a reviewer still at work
// keeps it waiting (Notes.ReviewWaits; baton watch asks again). Ported from cycle_roles (dotfiles task/cycle.sh).
func (s *Service) roles(ctx context.Context, t Task, prev, next model.Stage) error {
	if !s.Roles {
		return nil
	}
	if next != model.StageCheck {
		t.Notes.ReviewWaits(false)
	}
	nr := cycle.RoleOf(next)
	var place placement
	if nr != "" {
		var err error
		if place, err = s.place(ctx, t); err != nil && !errors.Is(err, errHandBack) || place.down {
			// nothing is touched: a review that cannot start stays pending
			s.Warn(fmt.Sprintf("could not start the %s of %s", nr, t.ID))
			if nr == model.RoleReviewer {
				t.Notes.ReviewWaits(true)
			}
			return err
		}
		if err != nil {
			return err // before anything is done: the bash runs the whole effect
		}
	}
	if prev == model.StageCheck && next != model.StageCheck {
		s.parkRole(ctx, t, model.RoleReviewer)
		s.parkRole(ctx, t, model.RoleTester)
	}
	if nr == "" {
		return nil
	}
	if nr == model.RoleReviewer {
		if old := t.Notes.Field("session_reviewer"); old != "" {
			closed, ok := s.freshReviewer(ctx, t, place, old)
			if !ok {
				if t.Notes.ReviewWaits(true) {
					s.Warn(fmt.Sprintf("the reviewer of %s is still at work: the fresh review waits", t.ID))
					t.Notes.Log("check: the previous reviewer is still busy; the fresh review starts when it stops")
				}
				return nil
			}
			_ = t.Notes.SetField("previous_reviewer", previousReviewers(t.Notes.Field("previous_reviewer"), old, closed))
			_ = t.Notes.DelField("session_reviewer")
		}
		if prev == model.StageCheck {
			s.parkRole(ctx, t, model.RoleTester) // it tests again after the review
		}
		heads := t.Notes.Heads() // before the briefing: a commit made meanwhile belongs to the next review
		err := s.briefAt(ctx, t, place, nr, string(next))
		if err != nil { // the next try starts afresh: no session to make way for
			_ = t.Notes.DelField("session_reviewer")
			heads = ""
		}
		if werr := t.Notes.SetReviewing(heads); werr != nil {
			s.Warn("could not write what the reviewer of " + t.ID + " looks at: " + werr.Error())
		}
		t.Notes.ReviewWaits(err != nil)
		return err
	}
	return s.briefAt(ctx, t, place, nr, string(next))
}

// previousReviewers puts the sessions that made way in front of previous_reviewer: old (session_reviewer), then the
// cleared reviewer's own session when it differs (task stats attributes both to the reviewer).
func previousReviewers(prevs, old, closed string) string {
	v := old
	if closed != "" && closed != old {
		v += "," + closed
	}
	if prevs != "" {
		v += "," + prevs
	}
	return v
}

// freshReviewer makes way for a fresh reviewer in the review tab: a new pane opens under the old one, then the old
// one closes; a working or blocked reviewer is left alone (false). It returns the session of the agent that made way
// ("" when none ran): after a /clear it is not old. Ported from cycle_fresh_reviewer (task/cycle.sh).
func (s *Service) freshReviewer(ctx context.Context, t Task, place placement, old string) (string, bool) {
	if _, err := s.Mux.Snapshot(ctx); err != nil {
		return "", false // nobody knows whether it works
	}
	a, ok := s.agentOf(ctx, old)
	if !ok { // after a /clear the old reviewer runs a new session under the same name: it makes way too
		if b, found, err := s.Mux.Agent(ctx, s.name(t, model.RoleReviewer)); err == nil && found {
			a, ok = b, true
		}
	}
	if !ok {
		return "", true
	}
	if st := s.statusOf(ctx, a); mux.Busy(st) {
		return "", false
	}
	rt, err := s.roleTab(ctx, t, place, model.RoleReviewer)
	if err != nil {
		_ = s.Mux.ClosePane(ctx, a.PaneID)
		return a.Session, true
	}
	p, _ := s.Mux.Pane(ctx, a.PaneID)
	if p.TabID == rt {
		np, err := s.Mux.Split(ctx, a.PaneID, "down", t.Dir, 0)
		_ = s.Mux.ClosePane(ctx, a.PaneID)
		if err == nil {
			_ = s.Mux.RenamePane(ctx, np, string(model.RoleReviewer))
		}
		return a.Session, true
	}
	_ = s.Mux.ClosePane(ctx, a.PaneID) // an older split elsewhere: the review tab takes over
	return a.Session, true
}

// brief starts (or finds) the role and sends it its briefing. Ported from cycle_brief_role (dotfiles task/cycle.sh).
func (s *Service) brief(ctx context.Context, t Task, r model.Role, what string) error {
	place, err := s.place(ctx, t)
	if err != nil {
		return err
	}
	return s.briefAt(ctx, t, place, r, what)
}

// briefAt fails when the role did not get its briefing (warned here): the caller keeps what makes it try again.
func (s *Service) briefAt(ctx context.Context, t Task, place placement, r model.Role, what string) error {
	notStarted := fmt.Errorf("could not start the %s of %s", r, t.ID)
	if place.down {
		s.Warn(notStarted.Error())
		return notStarted
	}
	snap := t.Notes.Cycle()
	// the reviewer's / tester's tab comes to the front when the user moved the stage
	focus := (r == model.RoleReviewer || r == model.RoleTester) && lastBy(snap.State) == "user"
	name, err := s.roleUp(ctx, t, place, r, focus)
	if err != nil {
		s.Warn(notStarted.Error())
		return notStarted
	}
	now := t.Notes.Cycle()
	if what == "test" {
		now.State.EnvBlocked = nil // the preflight passed: the caller empties it once the tester has this
	}
	if s.Mux.Prompt(ctx, name, cycle.Briefing(t.ID, what, now, s.Env.Brief[string(r)])+s.Env.BriefSuffix) != nil {
		s.Warn("could not brief " + name)
		return errors.New("could not brief " + name)
	}
	if place.headless {
		t.Notes.Log(fmt.Sprintf("cycle: %s → %s (%s): briefing printed (no multiplexer)", what, r, name))
		return nil
	}
	t.Notes.Log(fmt.Sprintf("cycle: %s → %s (%s) briefed", what, r, name))
	return nil
}

// lastBy is who made the last stage move ("user" when unknown, as TASK_STAGE_BY's default).
func lastBy(st model.State) string {
	if n := len(st.StageLog); n > 0 && st.StageLog[n-1].By != "" {
		return st.StageLog[n-1].By
	}
	return "user"
}
