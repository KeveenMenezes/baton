package cycle

import (
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Merged reports whether the task's code is in: every pull request the last sync saw is merged (at least one), and
// in this round — a merge older than the task's last way back from ship or done belongs to the round before.
func Merged(st model.State, prs []model.PR) bool {
	since := reopenedAt(st)
	for _, p := range prs {
		if !p.Merged {
			return false
		}
		if at, err := time.Parse(time.RFC3339, p.MergedAt); err == nil && at.Unix() < since {
			return false
		}
	}
	return len(prs) > 0
}

// Reopened reports whether the task ever went back to build from ship or an end.
func Reopened(st model.State) bool { return reopenedAt(st) > 0 }

// reopenedAt is when the task last went back to build from ship or an end; 0 when it never did.
func reopenedAt(st model.State) int64 {
	for i := len(st.StageLog) - 1; i >= 0; i-- {
		if t := st.StageLog[i]; t.Stage == model.StageBuild && (t.From == model.StageShip || Finished(t.From)) {
			return t.TS
		}
	}
	return 0
}
