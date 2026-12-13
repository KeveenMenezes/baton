package cycle

import (
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]model.Stage{
		"dev": model.StageBuild, "review": model.StageCheck, "pr": model.StageShip,
		"pausada": model.StagePaused, "build": model.StageBuild, "weird": "weird",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStepOK(t *testing.T) {
	tests := []struct {
		prev, next model.Stage
		check      bool
		want       bool
	}{
		{model.StageNone, model.StageShip, true, true},
		{model.StageBuild, model.StageCheck, true, true},
		{model.StageCheck, model.StageShip, true, true},
		{model.StageCheck, model.StageBuild, true, true},
		{model.StageShip, model.StageBuild, true, true},
		{model.StageShip, model.StageDone, true, true},
		{model.StageBuild, model.StageShip, false, true},
		{model.StageBuild, model.StageShip, true, false},
		{model.StageBuild, model.StageDone, true, false},
		{model.StageCheck, model.StageDone, true, false},
		{model.StageShip, model.StagePaused, true, true},
		{model.StagePaused, model.StageShip, true, true},
		{model.StageBuild, model.StageDiscarded, true, true},
	}
	for _, tt := range tests {
		if got := StepOK(tt.prev, tt.next, tt.check); got != tt.want {
			t.Errorf("StepOK(%q, %q, check=%v) = %v, want %v", tt.prev, tt.next, tt.check, got, tt.want)
		}
	}
}

func TestMove(t *testing.T) {
	at := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	st, err := Move(model.State{}, model.StageBuild, "user", at)
	if err != nil || st.Stage != model.StageBuild || st.Rounds != 0 || len(st.History) != 1 {
		t.Fatalf("first move: %+v, %v", st, err)
	}
	st.PlanApproved = true
	st, _ = Move(st, model.StageCheck, "implementer", at)
	st, _ = Move(st, model.StageBuild, "reviewer", at)
	if st.Rounds != 1 || !st.PlanApproved {
		t.Fatalf("back from check keeps the plan and adds a round: %+v", st)
	}
	st, _ = Move(st, model.StageShip, "user", at)
	st, _ = Move(st, model.StageBuild, "user", at)
	if st.Rounds != 2 || st.PlanApproved {
		t.Fatalf("a PR round needs the plan again: %+v", st)
	}
	if _, err := Move(st, "nope", "user", at); err == nil {
		t.Fatal("an invalid stage must fail")
	}
}
