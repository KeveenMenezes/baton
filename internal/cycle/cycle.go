package cycle

import (
	"fmt"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Stages are the cycle's steps, in order; Exits end (or suspend) it.
var (
	Stages = []model.Stage{model.StageBuild, model.StageCheck, model.StageShip}
	Exits  = []model.Stage{model.StageDone, model.StageDiscarded, model.StagePaused}
)

// legacy maps older stage names (the 6-stage cycle, Portuguese exits) to the current ones.
// Ported from cycle_norm (dotfiles task/cycle.sh).
var legacy = map[string]model.Stage{
	"plan": model.StageBuild, "dev": model.StageBuild, "docs": model.StageBuild,
	"review": model.StageCheck, "test": model.StageCheck, "pr": model.StageShip,
	"descartada": model.StageDiscarded, "pausada": model.StagePaused,
}

// Normalize returns the current name of s (older names are mapped; unknown ones pass through).
func Normalize(s string) model.Stage {
	if n, ok := legacy[s]; ok {
		return n
	}
	return model.Stage(s)
}

// Valid reports whether s is a stage or an exit.
func Valid(s model.Stage) bool {
	for _, v := range append(append([]model.Stage{}, Stages...), Exits...) {
		if s == v {
			return true
		}
	}
	return false
}

// StepOK reports whether prev → next is a usual transition: build → check → ship (build → ship when the check
// is skipped), back to build from check or ship, anything → paused / discarded, done only from ship; from no
// stage or from paused anything goes. An unusual step is not forbidden: the caller warns and asks.
// Ported from cycle_step_ok (dotfiles task/cycle.sh).
func StepOK(prev, next model.Stage, checkNeeded bool) bool {
	switch {
	case !checkNeeded && prev == model.StageBuild && next == model.StageShip:
		return true
	case prev == model.StageNone, prev == model.StagePaused, prev == next,
		next == model.StagePaused, next == model.StageDiscarded:
		return true
	case next == model.StageDone:
		return prev == model.StageShip
	}
	switch [2]model.Stage{prev, next} {
	case [2]model.Stage{model.StageBuild, model.StageCheck},
		[2]model.Stage{model.StageCheck, model.StageShip},
		[2]model.Stage{model.StageCheck, model.StageBuild},
		[2]model.Stage{model.StageShip, model.StageBuild}:
		return true
	}
	return false
}

// Move applies next to st: a step back to build from check or ship starts a new round; a first stage or a
// colleague's PR round (ship → build) needs the plan approved again. It returns an error only for an invalid
// stage; whether the step is usual is StepOK's question.
func Move(st model.State, next model.Stage, by string, at time.Time) (model.State, error) {
	if !Valid(next) {
		return st, fmt.Errorf("stage %q: one of %v or an exit: %v", next, Stages, Exits)
	}
	prev := st.Stage
	if next == model.StageBuild && (prev == model.StageCheck || prev == model.StageShip) {
		st.Rounds++
	}
	if prev == model.StageNone || (prev == model.StageShip && next == model.StageBuild) {
		st.PlanApproved = false
	}
	st.History = append(st.History, model.Transition{From: prev, To: next, At: at, By: by})
	st.Stage, st.Ready = next, nil
	return st, nil
}
