package cycle

import (
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

func TestMerged(t *testing.T) {
	stamp := func(d time.Duration) string { return at.Add(d).UTC().Format(time.RFC3339) }
	reopened := model.State{StageLog: []model.Transition{
		{Stage: model.StageShip, From: model.StageCheck, Stamp: StampOf(at.Add(-time.Hour))},
		{Stage: model.StageBuild, From: model.StageShip, Stamp: StampOf(at)},
		{Stage: model.StageBuild, From: model.StageCheck, Stamp: StampOf(at.Add(2 * time.Hour))}}}
	tests := []struct {
		name string
		st   model.State
		prs  []model.PR
		want bool
	}{
		{"no PR", model.State{}, nil, false},
		{"merged", model.State{}, []model.PR{{Merged: true, MergedAt: stamp(0)}}, true},
		{"merged, no time in the file", reopened, []model.PR{{Merged: true}}, true},
		{"one of two", model.State{}, []model.PR{{Merged: true}, {}}, false},
		{"merged in the round before", reopened, []model.PR{{Merged: true, MergedAt: stamp(-time.Minute)}}, false},
		{"merged in this round", reopened, []model.PR{{Merged: true, MergedAt: stamp(time.Minute)}}, true},
	}
	for _, tt := range tests {
		if got := Merged(tt.st, tt.prs); got != tt.want {
			t.Errorf("%s: %v", tt.name, got)
		}
	}
}
