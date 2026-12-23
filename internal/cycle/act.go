package cycle

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// The action layer's decisions (baton act, ADR 0014): what `advance` does now, and how a move is undone.

// UndoWindow is how long a move can be undone.
const UndoWindow = time.Minute

// ErrNothing is `advance` with nothing waiting for the user.
var ErrNothing = errors.New("nothing to confirm (no plan or stage proposed)")

// Advance is the user's yes to whatever waits: the plan is approved, a proposed stage is entered, a task in ship
// with a merged PR is done. With none of them it is ErrNothing and nothing changes. gate says it was the plan
// (no undo: the implementer starts to code at once).
func Advance(st model.State, id string, merged bool, by string, f Facts, at time.Time) (o Outcome, gate bool, err error) {
	switch {
	case st.Ready != nil && st.Ready.Kind == "plan":
		o, err = Approve(st, id, "", "")
		return o, true, err
	case st.Ready != nil:
		return SetStage(st, id, st.Ready.Next, by, true, f, at), false, nil
	case st.Stage == model.StageShip && merged:
		return SetStage(st, id, model.StageDone, by, true, f, at), false, nil
	}
	return Outcome{}, false, ErrNothing
}

// Undo is what it takes to take a move back: the state before it, the state it left (another state now means
// someone moved the task since) and what was on screen.
type Undo struct {
	Verb   string // stage | park
	At     time.Time
	Before model.State
	After  model.State
	Parked bool     // the task was parked already
	Screen bool     // the task was on screen
	Roles  []string // the roles whose agents were running
}

// The refusals of an undo.
var (
	ErrNoUndo   = errors.New("nothing to undo")
	ErrTooLate  = fmt.Errorf("too late to undo (%d s)", int(UndoWindow.Seconds()))
	ErrMovedOn  = errors.New("not undone: the task changed since that move")
	errBadClock = errors.New("not undone: the move is in the future")
)

// Take undoes u: the stage, the proposal, the rounds and the plan's approval are what they were (the stage history
// keeps both moves). An agent the move briefed is not called back: the warning says so.
func (u Undo) Take(st model.State, by string, at time.Time) (Outcome, error) {
	switch age := at.Sub(u.At); {
	case age > UndoWindow:
		return Outcome{}, ErrTooLate
	case age < -UndoWindow:
		return Outcome{}, errBadClock
	case !sameMove(st, u.After):
		return Outcome{}, ErrMovedOn
	}
	if u.Verb == "park" {
		return Outcome{State: st, Log: []string{"undo: park"}, Message: "park undone"}, nil
	}
	from, to := st.Stage, u.Before.Stage
	n := u.Before
	n.StageLog = append(slices.Clone(st.StageLog), model.Transition{Stage: to, From: from, Stamp: StampOf(at), By: by})
	o := Outcome{State: n}
	o.log(fmt.Sprintf("undo: stage: %s → %s", none(from), none(to)))
	o.effect("relabel")
	if r := RoleOf(from); r != "" && from != to {
		o.Warnings = append(o.Warnings, fmt.Sprintf("the %s was already briefed for %s: stop it if it is working", r, from))
	}
	o.Message = "undone: back to " + none(to)
	return o, nil
}

// sameMove reports whether a and b are the same point of the cycle (env_blocked aside: an effect of the move sets it).
func sameMove(a, b model.State) bool {
	if (a.Ready == nil) != (b.Ready == nil) || a.Ready != nil && *a.Ready != *b.Ready {
		return false
	}
	return a.Stage == b.Stage && a.Rounds == b.Rounds && a.PlanApproved == b.PlanApproved &&
		a.CheckPhase == b.CheckPhase && a.Check == b.Check && len(a.StageLog) == len(b.StageLog)
}
