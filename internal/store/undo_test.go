package store

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
)

func TestUndoRoundTrip(t *testing.T) {
	s, dir := New(nil), t.TempDir()
	if _, err := s.Undo(dir); !errors.Is(err, cycle.ErrNoUndo) {
		t.Fatalf("no file: %v", err)
	}
	at := time.Date(2026, 12, 22, 10, 0, 0, 5000, time.UTC)
	u := cycle.Undo{Verb: "stage", At: at, Screen: true, Roles: []string{"implementer"},
		Before: model.State{Stage: model.StageBuild, Rounds: 1, PlanApproved: true, Check: "yes",
			Ready: &model.Ready{Next: model.StageCheck, Kind: "stage"}},
		After: model.State{Stage: model.StageShip, Rounds: 1, PlanApproved: true, Check: "yes"}}
	if err := s.WriteUndo(dir, u); err != nil {
		t.Fatal(err)
	}
	got, err := s.Undo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got.Verb != u.Verb || !got.At.Equal(at) || !reflect.DeepEqual(got.Roles, u.Roles) || got.Before.Stage != model.StageBuild ||
		got.After.Stage != model.StageShip || got.Before.Ready == nil || *got.Before.Ready != *u.Before.Ready ||
		got.Before.Rounds != 1 || !got.Before.PlanApproved || got.Before.Check != "yes" {
		t.Errorf("read back %+v", got)
	}
	// swapped only while it is still the last move
	later, other := u, u
	later.At, other.At = at.Add(time.Second), at.Add(2*time.Second)
	for _, c := range []struct {
		name string
		was  time.Time
		to   *cycle.Undo
		want time.Time
	}{{"still the last", at, &later, later.At}, {"another move since", at, &other, later.At}, {"another, nothing", at, nil, later.At}} {
		if err := s.SwapUndo(dir, c.was, c.to); err != nil {
			t.Fatal(err)
		}
		if got, err := s.Undo(dir); err != nil || !got.At.Equal(c.want) {
			t.Errorf("%s: %v %v", c.name, got.At, err)
		}
	}
	if err := s.SwapUndo(dir, later.At, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.SwapUndo(dir, later.At, &later); err != nil { // taken back meanwhile: it does not come back
		t.Fatal(err)
	}
	if _, err := s.Undo(dir); !errors.Is(err, cycle.ErrNoUndo) {
		t.Errorf("after the swap for nothing: %v", err)
	}
	if err := s.WriteUndo(dir, u); err != nil {
		t.Fatal(err)
	}
	ClearUndo(dir)
	if _, err := s.Undo(dir); !errors.Is(err, cycle.ErrNoUndo) {
		t.Errorf("after the clear: %v", err)
	}
}
