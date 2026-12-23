package tui

import (
	"strings"
	"testing"
)

func TestAct(t *testing.T) {
	for key, want := range map[string]string{"y": "act advance t", "p": "act park t", "a": "act ask t",
		"z": "act undo t", "s": "", "q": "", "": ""} {
		if got := strings.Join(Act("t", key), " "); got != want {
			t.Errorf("Act(%q) = %q, want %q", key, got, want)
		}
	}
	for key, want := range map[string]string{"b": "act stage t build", "c": "act stage t check", "s": "act stage t ship",
		"d": "act stage t done", "x": "act stage t discarded", "p": "act stage t paused", "z": "", "": ""} {
		if got := strings.Join(ActStage("t", key), " "); got != want {
			t.Errorf("ActStage(%q) = %q, want %q", key, got, want)
		}
	}
	if got := StageMenu(); got != "stage: b build · c check · s ship · d done · x discarded · p paused" {
		t.Errorf("StageMenu = %q", got)
	}
}
