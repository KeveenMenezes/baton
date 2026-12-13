package none

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
)

func TestStartPrintsTheCommand(t *testing.T) {
	var b bytes.Buffer
	err := Mux{W: &b}.StartAgent(context.Background(), mux.Start{Name: "t1-impl", Kind: "claude", Dir: "/tmp/t", Args: []string{"--resume", "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `cd "/tmp/t" && claude --resume x`) {
		t.Fatalf("output: %q", b.String())
	}
}

func TestPlacingPanesHandsBack(t *testing.T) {
	if _, _, err := (Mux{}).CreateTab(context.Background(), "w1", "/tmp", "review"); !errors.Is(err, mux.ErrNoScreen) {
		t.Fatalf("CreateTab: %v", err)
	}
	if _, ok, _ := (Mux{}).Agent(context.Background(), "x"); ok {
		t.Fatal("none knows no agent")
	}
}
