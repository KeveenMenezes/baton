package tui

import "strings"

// The action keys: the same letter does the same thing to a task in the hub, the cycle panel and the board. Each one
// is a verb of `baton act`, which never asks (ADR 0014).
const (
	KeyAdvance = "y"
	KeyStage   = "s" // then a letter of Stages
	KeyPark    = "p"
	KeyAsk     = "a"
	KeyUndo    = "z"
)

// ActionHelp is what the screens say about the action keys.
const ActionHelp = "y advance · s stage · p park · a ask the agent · z undo"

// StagePick is an entry of the stage picker.
type StagePick struct{ Key, Stage string }

// Stages is the stage picker, the same six everywhere.
var Stages = []StagePick{{"b", "build"}, {"c", "check"}, {"s", "ship"}, {"d", "done"}, {"x", "discarded"}, {"p", "paused"}}

// StageMenu is the picker on one line.
func StageMenu() string {
	l := make([]string, len(Stages))
	for i, s := range Stages {
		l[i] = s.Key + " " + s.Stage
	}
	return "stage: " + strings.Join(l, " · ")
}

// ActStage is the action of the picker's letter key on the task id; nil when no stage has that letter.
func ActStage(id, key string) []string {
	for _, s := range Stages {
		if s.Key == key {
			return []string{"act", "stage", id, s.Stage}
		}
	}
	return nil
}

// Act is the action of a key on the task id; nil when the key is not one (KeyStage needs its second letter).
func Act(id, key string) []string {
	verb := map[string]string{KeyAdvance: "advance", KeyPark: "park", KeyAsk: "ask", KeyUndo: "undo"}[key]
	if verb == "" {
		return nil
	}
	return []string{"act", verb, id}
}
