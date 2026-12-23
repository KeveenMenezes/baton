package cycle

import (
	"fmt"
	"strconv"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Effect is something the multiplexer side does after a transition (internal/screen runs it, ADR 0005): the kind
// first, then its arguments.
//
//	relabel                     the task's workspace reports its stage (visual_report)
//	roles <prev> <next>         the new stage's role gets its briefing, the previous one is parked (cycle_roles);
//	                            check check is a fresh review of the new commits
//	exit <stage> <0|1>          what an exit does: close the finished task, park (cycle_exit; 1 = --yes: no questions)
//	notify-ready <next> <kind>  the user is told a proposal waits (visual_notify_ready)
//	say-implementer <message>   a prompt to the implementer, when it runs (cycle_say_implementer)
//	brief <role> <what>         start or find the role and send it its briefing (cycle_brief_role)
//	park-role <role>            close the role's pane when idle (cycle_park_role)
//	start-tester                the preflight, then the tester's briefing (cycle_start_tester)
//	map-pane                    the map panel appears under the cycle panel (cycle_map_pane_if_needed)
type Effect []string

// Facts are what a transition needs from outside the state: the acceptance criteria, the open blocking findings and
// who is asking.
type Facts struct {
	Passing, Total int    // acceptance criteria passing / in all
	Blocking       string // the open blocking findings in one line; "" when none
	Prog           string // the command's name in the messages ("": baton)

	Role        model.Role // the role agent that runs the command ("": not known, or the user)
	ReviewWaits bool       // a fresh review waits for the running reviewer to stop
}

// onScreen is where the user answers a proposal: a key, never a command to type.
const onScreen = "y in its cycle panel or hub"

func (f Facts) prog() string { return progOr(f.Prog) }

func progOr(p string) string {
	if p == "" {
		return "baton"
	}
	return p
}

// AllPass reports whether every criterion passes (no criteria counts as yes).
func (f Facts) AllPass() bool { return f.Total == 0 || f.Passing == f.Total }

// Count is "N/M" passing.
func (f Facts) Count() string { return fmt.Sprintf("%d/%d", f.Passing, f.Total) }

// Outcome is what a transition did: the new state, the Log entries to write (in order), the effects to run after
// them, warnings and messages for stderr (without the task label in front): Infos come from a transition made on
// the way (ready check runs stage check, which says where the task is), Message closes.
type Outcome struct {
	State    model.State
	Log      []string
	Effects  []Effect
	Warnings []string
	Infos    []string
	Message  string
}

func (o *Outcome) log(s string) { o.Log = append(o.Log, s) }
func (o *Outcome) effect(kind string, a ...string) {
	o.Effects = append(o.Effects, append(Effect{kind}, a...))
}
func (o *Outcome) merge(p Outcome) {
	o.State = p.State
	o.Log = append(o.Log, p.Log...)
	o.Effects = append(o.Effects, p.Effects...)
	o.Warnings = append(o.Warnings, p.Warnings...)
	o.Infos = append(o.Infos, p.Infos...)
	if p.Message != "" {
		o.Infos = append(o.Infos, p.Message)
	}
}

// StampOf is at as the state file keeps it.
func StampOf(at time.Time) model.Stamp {
	return model.Stamp{At: at.Format("2006-01-02T15:04:05-0700"), TS: at.Unix()}
}

// SetStage moves the task to s (valid; whether the step is usual is StepOK's question, asked before). A step back
// to build from check or ship starts a round; a round back from check keeps the approved plan, a first stage, a
// colleague's PR round (ship → build) or a reopened task (done → build) needs it again. check → check is a fresh
// review of the same round. Going to ship with failing criteria warns, never refuses.
// Ported from cmd_stage (dotfiles task/cycle.sh).
func SetStage(st model.State, id string, s model.Stage, by string, yes bool, f Facts, at time.Time) Outcome {
	prev := st.Stage
	if (prev == model.StageCheck || prev == model.StageShip) && s == model.StageBuild {
		st.Rounds++
	}
	if prev == model.StageNone || (s == model.StageBuild && (prev == model.StageShip || Finished(prev))) {
		st.PlanApproved = false
	}
	st.CheckPhase = ""
	if s == model.StageCheck {
		st.CheckPhase = model.PhaseReview
	}
	st.EnvBlocked = []string{}
	st.StageLog = append(append([]model.Transition{}, st.StageLog...),
		model.Transition{Stage: s, From: prev, Stamp: StampOf(at), By: by})
	st.Stage, st.Ready = s, nil
	o := Outcome{State: st}
	if prev != s {
		o.log(fmt.Sprintf("stage: %s → %s", none(prev), s))
	}
	if s == model.StageShip && prev != model.StageShip && !f.AllPass() {
		o.Warnings = append(o.Warnings, fmt.Sprintf("acceptance %s passing (%s accept %s list)", f.Count(), f.prog(), id))
		o.log(fmt.Sprintf("ship with acceptance %s passing", f.Count()))
	}
	o.effect("relabel")
	if prev != s || s == model.StageCheck {
		o.effect("roles", string(prev), string(s))
	}
	o.effect("exit", string(s), bit(yes))
	o.Message = StageText(o.State, id, f.Prog)
	return o
}

// Finished reports whether s is an end of the cycle: the task has nothing left to do.
func Finished(s model.Stage) bool { return s == model.StageDone || s == model.StageDiscarded }

func none(s model.Stage) string {
	if s == model.StageNone {
		return "none"
	}
	return string(s)
}

func bit(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// StageText is what `stage` prints for the task: its stage, and the proposal waiting for the user (prog: the
// command's name in the hints).
func StageText(st model.State, id, prog string) string {
	prog = progOr(prog)
	s := string(st.Stage)
	if s == "" {
		s = fmt.Sprintf("stage not set (%s open %s starts it in build)", prog, id)
	}
	if st.Ready != nil {
		s += fmt.Sprintf(" · ready for %s (%s)", st.Ready.Next, onScreen)
	}
	return s
}

// SetCheck records the check decision (at the plan gate it also changes the proposal); why defaults to who set it.
// Ported from cycle_set_check (dotfiles task/cycle.sh).
func SetCheck(st model.State, v, why, by string) Outcome {
	if why == "" {
		why = "set by the " + by
	}
	st.Check, st.CheckWhy = v, &why
	if st.Ready != nil && st.Ready.Kind == "plan" {
		r := *st.Ready
		r.Check, r.CheckWhy = v, why
		st.Ready = &r
	}
	o := Outcome{State: st}
	o.log(fmt.Sprintf("check: %s — %s", v, why))
	return o
}

// setReady records a proposal (one Log line per new proposal: the same next and note again only refreshes it).
// Ported from cycle_set_ready (dotfiles task/cycle.sh).
func setReady(st model.State, next model.Stage, note, kind, chk, why string, at time.Time) Outcome {
	same := st.Ready != nil && st.Ready.Next == next && st.Ready.Note == note
	r := &model.Ready{Next: next, From: st.Stage, Stamp: StampOf(at), Note: note, Kind: kind}
	if chk != "" {
		r.Check, r.CheckWhy = chk, why
	}
	st.Ready = r
	o := Outcome{State: st}
	if !same {
		line := "ready: "
		if note != "" {
			line += note + " — "
		}
		if kind != "" {
			line += kind + ", "
		}
		if chk != "" {
			line += "check " + chk
			if why != "" {
				line += " (" + why + ")"
			}
			line += ", "
		}
		o.log(line + fmt.Sprintf("next %s (waiting for the user)", next))
	}
	o.effect("relabel")
	if !same {
		o.effect("notify-ready", string(next), kind)
	}
	return o
}

// Ready is the agent saying its part is done. In build, ready build asks for the plan approval (gate 1, with the
// plan's check decision) and ready check starts the check once the plan is approved (with check no: straight to
// ship); in check, ready check ends the review — or, from the implementer (new
// commits), starts a fresh one —, ready build sends the task back (a failed test), ready ship proposes
// ship (gate 2); in ship, ready build starts a new round. Anything else waits for the user.
// next must be valid; chk/why come from ParseCheck ("" when not given).
// Ported from cmd_ready (dotfiles task/cycle.sh).
func Ready(st model.State, id string, next model.Stage, note, chk, why string, f Facts, at time.Time) Outcome {
	s := st.Stage
	with := func(note string) string {
		if note != "" {
			return " — " + note
		}
		return ""
	}
	switch [2]model.Stage{s, next} {
	case [2]model.Stage{model.StageBuild, model.StageBuild}:
		o := setReady(st, model.StageBuild, note, "plan", chk, why, at)
		o.Message = "plan ready"
		if chk != "" {
			o.Message += " (check: " + chk + ")"
		}
		o.Message += " — the user approves it (" + onScreen + ")"
		return o
	case [2]model.Stage{model.StageBuild, model.StageCheck}:
		if st.PlanApproved && !st.CheckNeeded() {
			o := Outcome{State: st}
			o.log("ready: build done" + with(note) + "; check skipped (plan: check no) → straight to ship")
			o.merge(SetStage(st, id, model.StageShip, "agent", true, f, at))
			o.Message = "build done: check skipped (check: no) — now in ship"
			return o
		}
		if st.PlanApproved {
			o := Outcome{State: st}
			o.log("ready: build done" + with(note) + "; the check starts")
			o.merge(SetStage(st, id, model.StageCheck, "agent", true, f, at))
			o.Message = "build done: the check started (reviewer, then tester)"
			return o
		}
	case [2]model.Stage{model.StageCheck, model.StageCheck}:
		switch {
		case f.Role == model.RoleImplementer:
			o := Outcome{State: st}
			o.log("ready: new commits during check" + with(note) + "; a fresh review starts")
			o.merge(SetStage(st, id, model.StageCheck, "agent", true, f, at))
			o.Message = "a fresh review of the new commits starts by itself"
			return o
		case f.ReviewWaits:
			o := Outcome{State: reviewed(st)}
			o.log("check: review of older commits done" + with(note) + "; a fresh review follows")
			o.effect("roles", string(model.StageCheck), string(model.StageCheck))
			o.Message = "the code changed during the review: a fresh reviewer starts when you stop"
			return o
		}
		if st.CheckPhase == model.PhaseReview {
			o := ReviewDone(st, id, note, f, at)
			o.Message = "review done"
			return o
		}
	case [2]model.Stage{model.StageCheck, model.StageShip}:
		if f.Role == model.RoleTester && st.CheckPhase == model.PhaseReview {
			return Outcome{State: st, Message: "not proposed: the code changed, a fresh review runs first (then the tester)"}
		}
	case [2]model.Stage{model.StageCheck, model.StageBuild}, [2]model.Stage{model.StageShip, model.StageBuild}:
		if f.Role == model.RoleReviewer && s == model.StageCheck && st.CheckPhase == model.PhaseReview {
			st = reviewed(st)
		}
		o := Outcome{State: st}
		o.log("ready: back to build" + with(note))
		o.merge(SetStage(st, id, model.StageBuild, "agent", true, f, at))
		if note != "" {
			o.effect("say-implementer", fmt.Sprintf("Back to build from %s: %s", s, note))
		}
		o.Message = "back to build (round " + strconv.Itoa(o.State.Rounds) + ")"
		return o
	}
	o := setReady(st, next, note, "", "", "", at)
	acc := ""
	if next == model.StageShip && !f.AllPass() {
		acc = fmt.Sprintf(" (warning: acceptance %s passing)", f.Count())
	}
	o.Message = fmt.Sprintf("ready for %s%s — the user confirms it (%s)", next, acc, onScreen)
	return o
}

// reviewed keeps the commits the reviewer was given as reviewed: the next review looks only at what came after them.
// Commits made while it worked are not among them.
func reviewed(st model.State) model.State {
	if st.Reviewing != "" {
		st.Reviewed = st.Reviewing
	}
	return st
}

// ReviewDone ends the review: open blocking findings send the task back to build (a new round); otherwise the
// check moves on to the tester (the bash side runs the preflight first).
// Ported from cycle_review_done (dotfiles task/cycle.sh).
func ReviewDone(st model.State, id, note string, f Facts, at time.Time) Outcome {
	st = reviewed(st)
	if f.Blocking != "" {
		o := Outcome{State: st}
		o.log("check: blocking findings open → back to build")
		o.merge(SetStage(st, id, model.StageBuild, "agent", true, f, at))
		return o
	}
	st.CheckPhase = model.PhaseTest
	o := Outcome{State: st}
	line := "check: review done"
	if note != "" {
		line += " — " + note
	}
	o.log(line + "; the tester starts")
	o.effect("park-role", string(model.RoleReviewer))
	o.effect("start-tester")
	return o
}

// ErrNotInBuild is returned by Approve outside build.
type ErrNotInBuild struct{ ID string }

func (e ErrNotInBuild) Error() string { return Label(e.ID) + " is not in build" }

// ErrNotThePlan is returned by Approve while another proposal waits: approving would drop it unanswered.
type ErrNotThePlan struct {
	ID   string
	Next model.Stage
}

func (e ErrNotThePlan) Error() string {
	return fmt.Sprintf("%s proposes %s, not the plan: confirm that first (y, or act advance)", Label(e.ID), e.Next)
}

// Approve is gate 1: the user approves the plan and its check decision (v from --check, else the plan's, else yes).
// Ported from cmd_approve (dotfiles task/cycle.sh).
func Approve(st model.State, id, v, why string) (Outcome, error) {
	if st.Stage != model.StageBuild {
		return Outcome{}, ErrNotInBuild{id}
	}
	if st.Ready != nil && st.Ready.Kind != "plan" {
		return Outcome{}, ErrNotThePlan{id, st.Ready.Next}
	}
	switch {
	case v != "":
		if why == "" {
			why = "set by the user"
		}
		st.Check, st.CheckWhy = v, &why
	case st.Ready != nil && st.Ready.Check != "":
		w := st.Ready.CheckWhy
		st.Check, st.CheckWhy = st.Ready.Check, &w
	default:
		st.Check, st.CheckWhy = "yes", nil
	}
	st.PlanApproved, st.Ready = true, nil
	o := Outcome{State: st}
	o.log(fmt.Sprintf("plan approved by the user (check: %s)", st.Check))
	o.effect("relabel")
	o.effect("brief", string(model.RoleImplementer), "plan-approved")
	o.Message = fmt.Sprintf("plan approved (check: %s)", st.Check)
	return o, nil
}
