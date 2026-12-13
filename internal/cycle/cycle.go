package cycle

import (
	"fmt"
	"regexp"
	"strings"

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

// NormalizeState maps the older stage names a state file may hold (stage, its history, the proposal).
// Ported from CYCLE_EN_JQ (dotfiles task/cycle.sh), which state_read applies.
func NormalizeState(st model.State) model.State {
	st.Stage = Normalize(string(st.Stage))
	if st.StageLog != nil {
		log := make([]model.Transition, len(st.StageLog))
		for i, t := range st.StageLog {
			t.Stage, t.From = Normalize(string(t.Stage)), Normalize(string(t.From))
			log[i] = t
		}
		st.StageLog = log
	}
	if st.Ready != nil {
		r := *st.Ready
		r.Next, r.From = Normalize(string(r.Next)), Normalize(string(r.From))
		st.Ready = &r
	}
	return st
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

// InvalidStage is the error for a stage that is neither a stage nor an exit.
func InvalidStage(s model.Stage) error {
	return fmt.Errorf("stage '%s': one of %s or an exit: %s", s, join(Stages), join(Exits))
}

func join(ss []model.Stage) string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = string(s)
	}
	return strings.Join(out, " ")
}

// IsStage reports whether s is one of the cycle's steps (not an exit, not none).
func IsStage(s model.Stage) bool {
	for _, v := range Stages {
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

// Unusual is the warning for a step StepOK refuses (the caller asks "move anyway?").
func Unusual(id string, prev, next model.Stage) string {
	return fmt.Sprintf("%s: %s → %s is not a usual step (build → check → ship, back to build, done only from ship)",
		Label(id), prev, next)
}

var numbered = regexp.MustCompile(`^([0-9]+)-(.+)$`)

// Label is how a task is named in messages: "8880 · slug" for a numbered id, else the id.
// Ported from task_label (dotfiles bin/task).
func Label(id string) string {
	if m := numbered.FindStringSubmatch(id); m != nil {
		return m[1] + " · " + m[2]
	}
	return id
}

// ParseCheck reads a --check value: "yes", "no" or "no: <why>" (case and spaces before the colon ignored).
// Ported from check_parse (dotfiles task/cycle.sh).
func ParseCheck(s string) (v, why string, err error) {
	head, rest, has := strings.Cut(s, ":")
	v = strings.ReplaceAll(strings.ToLower(head), " ", "")
	if has {
		why = strings.TrimLeft(rest, " ")
	}
	if v != "yes" && v != "no" {
		return "", "", fmt.Errorf(`--check: yes or no (optionally "no: <why>")`)
	}
	return v, why, nil
}
