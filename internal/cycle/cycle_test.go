package cycle

import (
	"testing"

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
