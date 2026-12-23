package cycle

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

func TestAdvance(t *testing.T) {
	at := time.Unix(1000, 0)
	plan := &model.Ready{Next: model.StageBuild, Kind: "plan", Check: "no", CheckWhy: "small"}
	cases := []struct {
		name   string
		st     model.State
		merged bool
		stage  model.Stage
		gate   bool
		err    error
	}{
		{"the plan is approved", model.State{Stage: model.StageBuild, Ready: plan}, false, model.StageBuild, true, nil},
		{"a proposal is entered", model.State{Stage: model.StageCheck, Ready: &model.Ready{Next: model.StageShip}}, false, model.StageShip, false, nil},
		{"a proposal goes before the merge", model.State{Stage: model.StageShip, Ready: &model.Ready{Next: model.StageBuild}}, true, model.StageBuild, false, nil},
		{"ship, merged: done", model.State{Stage: model.StageShip}, true, model.StageDone, false, nil},
		{"ship, not merged", model.State{Stage: model.StageShip}, false, "", false, ErrNothing},
		{"merged outside ship", model.State{Stage: model.StageBuild}, true, "", false, ErrNothing},
		{"nothing waits", model.State{Stage: model.StageBuild, PlanApproved: true}, false, "", false, ErrNothing},
	}
	for _, c := range cases {
		o, gate, err := Advance(c.st, "t1", c.merged, "user", Facts{}, at)
		if !errors.Is(err, c.err) || o.State.Stage != c.stage || gate != c.gate {
			t.Errorf("%s: stage %q gate %v err %v", c.name, o.State.Stage, gate, err)
		}
		if err == nil && o.State.Ready != nil {
			t.Errorf("%s: the proposal is still there", c.name)
		}
		if c.gate && (!o.State.PlanApproved || o.State.Check != "no") {
			t.Errorf("%s: %+v", c.name, o.State)
		}
	}
}

func TestApproveKeepsAnotherProposal(t *testing.T) {
	st := model.State{Stage: model.StageBuild, Ready: &model.Ready{Next: model.StageCheck}}
	_, err := Approve(st, "t1", "", "")
	if err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatalf("approve with check proposed: %v", err)
	}
}

func TestUndo(t *testing.T) {
	at := time.Unix(1000, 0)
	before := model.State{Stage: model.StageShip, Rounds: 1, PlanApproved: true, Check: "yes",
		Ready: &model.Ready{Next: model.StageBuild, Note: "PR round"}, StageLog: []model.Transition{{Stage: model.StageShip}}}
	after := SetStage(before, "t1", model.StageBuild, "user", true, Facts{}, at).State // a round, the plan's approval gone
	u := Undo{Verb: "stage", At: at, Before: before, After: after}

	o, err := u.Take(after, "user", at.Add(UndoWindow))
	if err != nil {
		t.Fatal(err)
	}
	got := o.State
	if len(got.StageLog) != 3 {
		t.Errorf("the history keeps both moves: %+v", got.StageLog)
	}
	got.StageLog = before.StageLog
	if !reflect.DeepEqual(got, before) {
		t.Errorf("state\n got %+v\nwant %+v", got, before)
	}
	if len(o.Warnings) != 1 || !strings.Contains(o.Warnings[0], "implementer") {
		t.Errorf("warnings %q", o.Warnings)
	}

	moved := after
	moved.Ready = &model.Ready{Next: model.StageCheck}
	blocked := after
	blocked.EnvBlocked = []string{"no VPN"}
	for _, c := range []struct {
		name string
		st   model.State
		in   time.Duration
		err  error
	}{
		{"too late", after, UndoWindow + time.Second, ErrTooLate},
		{"another proposal since", moved, time.Second, ErrMovedOn},
		{"already undone", o.State, time.Second, ErrMovedOn},
		{"the preflight of the move is not a change", blocked, time.Second, nil},
	} {
		if _, err := u.Take(c.st, "user", at.Add(c.in)); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}

	p := Undo{Verb: "park", At: at, Before: before, After: before}
	if o, err := p.Take(before, "user", at); err != nil || !reflect.DeepEqual(o.State, before) || len(o.Log) != 1 {
		t.Errorf("park: %+v %v", o, err)
	}
}
