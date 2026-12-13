package cycle

import (
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

func stamp(at string, ts int64) model.Stamp { return model.Stamp{At: at, TS: ts} }

// Ported from loop.py history (dotfiles task): the same rows, totals, text and JSON.
func TestHistory(t *testing.T) {
	st := model.State{Rounds: 1, StageLog: []model.Transition{
		{Stage: model.StageBuild, By: "user", Stamp: stamp("2026-12-13T10:00:00-0300", 1000)},
		{Stage: model.StageCheck, From: model.StageBuild, By: "agent", Stamp: stamp("2026-12-13T12:05:00-0300", 1000+7500)},
		{Stage: model.StageBuild, From: model.StageCheck, By: "agent", Stamp: stamp("2026-12-13T12:35:00-0300", 1000+9300)},
		{Stage: model.StageShip, From: model.StageBuild, By: "user", Stamp: stamp("2026-12-14T15:00:00-0300", 1000+9300+95400)},
	}}
	now := int64(1000 + 9300 + 95400 + 90)
	wantText := "2026-12-13 10:00          · → build      user         2h05m\n" +
		"2026-12-13 12:05      build → check      agent          30m\n" +
		"2026-12-13 12:35      check → build      agent         1d2h\n" +
		"2026-12-14 15:00      build → ship       user            1m\n" +
		"\ntime per stage: build 1d4h  check 30m  ship 1m   rounds: 1\n"
	if got := HistoryText(st, now); got != wantText {
		t.Errorf("text:\n%s\nwant\n%s", got, wantText)
	}
	wantJSON := `{"changes": [{"at": "2026-12-13T10:00:00-0300", "from": "", "stage": "build", "by": "user", "seconds": 7500}, ` +
		`{"at": "2026-12-13T12:05:00-0300", "from": "build", "stage": "check", "by": "agent", "seconds": 1800}, ` +
		`{"at": "2026-12-13T12:35:00-0300", "from": "check", "stage": "build", "by": "agent", "seconds": 95400}, ` +
		`{"at": "2026-12-14T15:00:00-0300", "from": "build", "stage": "ship", "by": "user", "seconds": 90}], ` +
		`"totals": {"build": 102900, "check": 1800, "ship": 90}, "rounds": 1}`
	if got := HistoryJSON(st, now); got != wantJSON {
		t.Errorf("json:\n%s\nwant\n%s", got, wantJSON)
	}
	empty := model.State{}
	if got := HistoryText(empty, now); got != "\ntime per stage: none   rounds: 0\n" {
		t.Errorf("empty text %q", got)
	}
	if got := HistoryJSON(empty, now); got != `{"changes": [], "totals": {}, "rounds": 0}` {
		t.Errorf("empty json %q", got)
	}
	// a missing timestamp counts 0; an unset stage is "not set"; non-ASCII is escaped as Python does
	odd := model.State{StageLog: []model.Transition{{By: "usuário"}, {Stage: model.StageBuild, Stamp: stamp("", 50)}}}
	if got := HistoryJSON(odd, 100); got != `{"changes": [{"at": "", "from": "", "stage": "not set", "by": "usu\u00e1rio", "seconds": 0}, `+
		`{"at": "", "from": "", "stage": "build", "by": "", "seconds": 50}], "totals": {"not set": 0, "build": 50}, "rounds": 0}` {
		t.Errorf("odd json %s", got)
	}
}

func TestHuman(t *testing.T) {
	for s, want := range map[int64]string{0: "0m", 59: "0m", 60: "1m", 3600: "1h00m", 3661: "1h01m", 86400: "1d0h", 90000: "1d1h"} {
		if got := Human(s); got != want {
			t.Errorf("Human(%d) = %s, want %s", s, got, want)
		}
	}
}
