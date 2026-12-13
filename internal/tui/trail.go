package tui

import (
	"strconv"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Trail is the herdr tab bar's right side: "● build ━ ○ check ─ ○ ship" for the focused pane's task (its stage lit
// in its color; "▮ paused" when paused; nothing outside a task: inTask false) and "⚑ N" in red (proposals waiting +
// blocked agents; nothing when 0). Ported from visual_trail (dotfiles task/visual.sh).
func Trail(inTask bool, stage model.Stage, flags int) string {
	out := ""
	if inTask {
		stages := []model.Stage{model.StageBuild, model.StageCheck, model.StageShip}
		for i, s := range stages {
			if s == stage {
				out += StageColor(string(s)) + "● " + string(s) + Reset
			} else {
				out += Dim + "○ " + string(s) + Reset
			}
			if i < len(stages)-1 {
				bar := "─"
				if s == stage {
					bar = "━"
				}
				out += " " + Dim + bar + Reset + " "
			}
		}
		if stage == model.StagePaused {
			out = Dim + "▮ paused" + Reset
		}
	}
	if flags > 0 {
		if out != "" {
			out += "  "
		}
		out += Red + "⚑ " + strconv.Itoa(flags) + Reset
	}
	return out
}
