package tui

import (
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Ported from the visual_trail cases of task/tests/unit.sh.
func TestTrail(t *testing.T) {
	for _, c := range []struct {
		in    bool
		stage model.Stage
		n     int
		want  string
	}{
		{true, model.StageCheck, 0, Dim + "○ build" + Reset + " " + Dim + "─" + Reset + " " + Amber + "● check" + Reset + " " +
			Dim + "━" + Reset + " " + Dim + "○ ship" + Reset},
		{true, model.StageNone, 2, Dim + "○ build" + Reset + " " + Dim + "─" + Reset + " " + Dim + "○ check" + Reset + " " +
			Dim + "─" + Reset + " " + Dim + "○ ship" + Reset + "  " + Red + "⚑ 2" + Reset},
		{true, model.StagePaused, 0, Dim + "▮ paused" + Reset},
		{false, model.StageBuild, 1, Red + "⚑ 1" + Reset},
		{false, model.StageNone, 0, ""},
	} {
		if got := Trail(c.in, c.stage, c.n); got != c.want {
			t.Errorf("Trail(%v, %q, %d) = %q, want %q", c.in, c.stage, c.n, got, c.want)
		}
	}
}
