package none

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/agentstate"
	"github.com/KeveenMenezes/baton/internal/mux"
)

func TestStartPrintsTheCommand(t *testing.T) {
	var b bytes.Buffer
	err := Mux{W: &b}.StartAgent(context.Background(), mux.Start{Name: "t1-impl", Kind: "claude", Dir: "/tmp/t", Args: []string{"--resume", "x"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "# start t1-impl in a terminal:\nsh -c 'cd \"$1\" && shift && export BATON_AGENT=\"$1\" && shift && exec \"$@\"' sh /tmp/t t1-impl claude --resume x\n") {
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

func TestAgentsFromTheRegistry(t *testing.T) {
	var b bytes.Buffer
	m := Mux{W: &b, Agents: func() []agentstate.Entry {
		return []agentstate.Entry{
			{Session: "s2", Status: "blocked", Cwd: "/t/t1", Name: "t1-impl"},
			{Session: "s1", Status: "idle", Cwd: "/t/t1", Name: "t1-impl"},
			{Session: "s3", Status: "working", Cwd: "/x"},
		}
	}}
	if !mux.IsHeadless(m) {
		t.Fatal("none is headless")
	}
	snap, err := m.Snapshot(context.Background())
	if err != nil || len(snap.Agents) != 3 || len(snap.Workspaces) != 0 || snap.Agents[0].Session != "s2" || snap.Agents[0].Status != "blocked" {
		t.Fatalf("snapshot: %+v %v", snap, err)
	}
	a, ok, _ := m.Agent(context.Background(), "t1-impl")
	if !ok || a.Session != "s2" {
		t.Fatalf("Agent: the newest of that name: %+v %v", a, ok)
	}
	if _, ok, _ := m.Agent(context.Background(), ""); ok {
		t.Fatal("an unnamed agent answers to no name")
	}
	if err := m.Prompt(context.Background(), "t1-impl", "Task t1, build."); err != nil || b.String() != "# paste into t1-impl:\nTask t1, build.\n" {
		t.Fatalf("Prompt: %q %v", b.String(), err)
	}
	if err := (Mux{}).Notify(context.Background(), "t", "b", ""); err != nil {
		t.Fatalf("no writer: %v", err)
	}
}
