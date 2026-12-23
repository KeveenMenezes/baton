package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/screen"
	"github.com/KeveenMenezes/baton/internal/store"
)

// The action layer (ADR 0014): the user's moves on a task, the same for the hub, the cycle panel, the board and a
// script. It never asks: what can be taken back runs at once and `act undo` takes it back within a minute. The last
// line it prints is what a screen shows.

const actUsage = "act advance|stage|park|ask|undo <id|.> [stage]"

func init() {
	register(Command{Name: "act", Usage: actUsage,
		Summary: "the screens' keys y s p a z: confirm what waits, set the stage, park, ask the agent, undo (never asks)", Run: runAct})
}

func runAct(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	rest, err := e.parse(actUsage, args, 3, nil)
	if err != nil {
		return err
	}
	verb, id, s := value(rest, 0), value(rest, 1), value(rest, 2)
	if verb == "" || id == "" || (verb == "stage") != (s != "") {
		return e.usage(actUsage)
	}
	r, err := e.task(id)
	if err != nil {
		return err
	}
	if life.Survive != nil { // a park, or a move that parks, may close the pane this runs in
		life.Survive()
	}
	switch verb {
	case "advance":
		return e.advance(r)
	case "stage":
		ns := cycle.Normalize(s)
		if !cycle.Valid(ns) {
			return cycle.InvalidStage(ns)
		}
		return e.stageAct(r, ns)
	case "park":
		if err := e.park(r, "manual", false); err != nil {
			return err
		}
		return e.stateOut(r, false, "parked"+e.undoHint(r))
	case "ask":
		msg, err := e.askStage(context.Background(), r)
		if err != nil {
			return err
		}
		return e.stateOut(r, false, msg)
	case "undo":
		return e.undo(r)
	}
	return e.usage(actUsage)
}

// undoHint is what follows a move's message: the close it made or not, and the offer to take it back (none once the
// task closed).
func (e *env) undoHint(r store.Ref) string {
	if _, err := e.st.Undo(r.NoteDir); err != nil {
		return e.exitNote
	}
	return e.exitNote + fmt.Sprintf(" · undo: z, or %s act undo %s (%d s)", e.Prog, r.ID, int(cycle.UndoWindow.Seconds()))
}

func (e *env) advance(r store.Ref) error {
	var gate bool
	o, err := e.move(r, func(st model.State, f cycle.Facts) (o cycle.Outcome, err error) {
		merged := e.mergedPRs(r.NoteDir, st)
		o, gate, err = cycle.Advance(st, r.ID, merged, e.StageBy, f, host.Now())
		return o, err
	}, "check_why")
	if err != nil {
		return err
	}
	if gate {
		return e.stateOut(r, false, o.Message)
	}
	return e.stateOut(r, false, o.Message+e.undoHint(r))
}

func (e *env) stageAct(r store.Ref, ns model.Stage) error {
	o, err := e.setStage(r, ns, true)
	if err != nil {
		return err
	}
	return e.stateOut(r, false, o.Message+e.undoHint(r))
}

// setStage moves the task to ns and keeps the move for an undo; yes: no questions (unmerged code keeps a finished task open).
func (e *env) setStage(r store.Ref, ns model.Stage, yes bool) (cycle.Outcome, error) {
	return e.move(r, func(st model.State, f cycle.Facts) (cycle.Outcome, error) {
		return cycle.SetStage(st, r.ID, ns, e.StageBy, yes, f, host.Now()), nil
	})
}

// move runs a transition of the user's and its effects. One that moved the stage is kept for an undo before its
// effects run (they may close this command's own pane) and stamped again after them: starting an agent is slow, and
// the minute is the user's.
func (e *env) move(r store.Ref, fn func(model.State, cycle.Facts) (cycle.Outcome, error), extra ...string) (cycle.Outcome, error) {
	f, err := e.facts(r.NoteDir)
	if err != nil {
		return cycle.Outcome{}, err
	}
	u := e.undoOf(r, "stage")
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) {
		u.Before = st
		return fn(st, f)
	}, extra...)
	if err != nil {
		return o, err
	}
	u.After = o.State
	if len(u.After.StageLog) == len(u.Before.StageLog) { // the plan's approval: no undo
		store.ClearUndo(r.NoteDir)
		e.apply(r, o)
		return o, nil
	}
	e.keepUndo(r, &u)
	e.apply(r, o)
	e.restampUndo(r, u)
	return o, nil
}

// park parks the task and keeps the move for an undo; a refusal (an agent works) is the error.
func (e *env) park(r store.Ref, reason string, force bool) error {
	st, err := e.st.State(r.NoteDir)
	if err != nil {
		return err
	}
	old, oldErr := e.st.Undo(r.NoteDir)
	u := e.undoOf(r, "park")
	u.Before = cycle.NormalizeState(st)
	u.After = u.Before
	e.keepUndo(r, &u)
	if err := e.screenOf().Park(context.Background(), e.screenTask(r), reason, force); err != nil {
		last := &old // nothing moved: the move before it is still the last
		if oldErr != nil {
			last = nil
		}
		_ = e.st.SwapUndo(r.NoteDir, u.At, last)
		return err
	}
	e.restampUndo(r, u)
	return nil
}

// undoOf is an undo with what is on screen now.
func (e *env) undoOf(r store.Ref, verb string) cycle.Undo {
	t := e.screenTask(r)
	return cycle.Undo{Verb: verb, Parked: t.Notes.Field("parked") != "", Screen: len(e.placesOnScreen(r)) > 0,
		Roles: e.screenOf().Running(context.Background(), t)}
}

func (e *env) keepUndo(r store.Ref, u *cycle.Undo) {
	u.At = host.Now()
	if err := e.st.WriteUndo(r.NoteDir, *u); err != nil {
		e.warn(cycle.Label(r.ID) + ": this move cannot be undone: " + err.Error())
	}
}

// restampUndo starts u's minute again, now that its effects ran; a move made on another screen meanwhile stays.
func (e *env) restampUndo(r store.Ref, u cycle.Undo) {
	was := u.At
	u.At = host.Now()
	if err := e.st.SwapUndo(r.NoteDir, was, &u); err != nil {
		e.warn(cycle.Label(r.ID) + ": the time to undo this move was not renewed: " + err.Error())
	}
}

// undo takes the task's last move back: the state, then what the move closed on screen (the same sessions).
func (e *env) undo(r store.Ref) error {
	u, err := e.st.Undo(r.NoteDir)
	if err != nil {
		return err
	}
	o, err := e.update(r.NoteDir, func(st model.State) (cycle.Outcome, error) { return u.Take(st, e.StageBy, host.Now()) }, "check_why")
	if err != nil {
		return err
	}
	if err := e.st.SwapUndo(r.NoteDir, u.At, nil); err != nil {
		e.warn(cycle.Label(r.ID) + ": " + err.Error())
	}
	e.apply(r, o)
	e.reopen(r, u)
	return e.stateOut(r, false, o.Message)
}

// reopen brings back what the move closed: the task's screen when it parked it, then the agents that were running.
func (e *env) reopen(r store.Ref, u cycle.Undo) {
	t := e.screenTask(r)
	parked := !u.Parked && t.Notes.Field("parked") != ""
	if parked && !u.Screen { // it was not on screen: only the mark goes
		if err := t.Notes.DelField("parked"); err != nil {
			e.warn(cycle.Label(r.ID) + ": still marked parked: " + err.Error())
		}
		return
	}
	if e.CycleOff || e.Effects != "" { // the tests record the effects instead of running them
		return
	}
	ctx, s := context.Background(), e.screenOf()
	if parked {
		if _, err := s.Open(ctx, t, false, false); err != nil {
			e.warn(cycle.Label(r.ID) + ": could not bring it back on screen: " + err.Error())
			return
		}
	}
	now := s.Running(ctx, t)
	for _, role := range u.Roles {
		if slices.Contains(now, role) {
			continue
		}
		if _, err := s.Agent(ctx, t, model.Role(role), false); err != nil {
			e.warn(fmt.Sprintf("%s: could not bring the %s back: %v", cycle.Label(r.ID), role, err))
		}
	}
}

// refused is a screen refusal (an agent works) as park prints it: a warning and exit 1.
func (e *env) refused(err error) error {
	var ref screen.Refused
	if errors.As(err, &ref) {
		e.warn(ref.Msg)
		return exitCode(1)
	}
	return err
}
