package cli

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// handoff prompts the agent and waits until it worked and is idle again.
func TestHandoff(t *testing.T) {
	w := newLifeWorld(t, nil)
	must(t)(w.run("new", "-", "ho", "--repo", "api", "--no-open"))
	sp, sg, st := handoffPoll, handoffGrace, handoffTimeout
	t.Cleanup(func() { handoffPoll, handoffGrace, handoffTimeout = sp, sg, st })
	handoffPoll, handoffGrace, handoffTimeout = time.Millisecond, time.Hour, time.Second
	m := &workThenIdle{Mux: &fake.Mux{Agents: []mux.Agent{{Name: "old", PaneID: "w1:p1"}}}}
	host.Mux = m
	if code, out, errw := w.run("handoff", "ho", "old"); code != 0 || !strings.Contains(out+errw, "TASK.md of ho updated by old") ||
		!m.Has("prompt old | This work is moving to a dedicated session for task ho.") {
		t.Errorf("handoff: %d %s %s %v", code, out, errw, m.Calls)
	}
	if code, _, _ := w.run("handoff", "ho", "nobody"); code == 0 {
		t.Error("handoff to nobody succeeded")
	}
}

// workThenIdle is an agent that works for three polls, then waits.
type workThenIdle struct {
	*fake.Mux
	n int
}

func (m *workThenIdle) Agent(ctx context.Context, name string) (mux.Agent, bool, error) {
	a, ok, err := m.Mux.Agent(ctx, name)
	if m.n++; m.n <= 3 {
		a.Status = "working"
	} else {
		a.Status = "idle"
	}
	return a, ok, err
}

// cycle --ask-stage (the cycle panel's key s) asks the implementer to propose a stage, and says so; without an
// implementer, or when the prompt fails, the message says why. Ported from cycle_ask_stage (dotfiles task/cycle.sh).
func TestAskStage(t *testing.T) {
	w := newLifeWorld(t, nil)
	must(t)(w.run("new", "-", "as", "--repo", "api", "--no-open"))
	m := &fake.Mux{}
	host.Mux = m
	if _, out, _ := w.run("cycle", "as", "--ask-stage"); !strings.Contains(out, "no implementer running (") {
		t.Errorf("no implementer: %q", out)
	}
	m.Agents = []mux.Agent{{Name: "tas-impl", PaneID: "w1:p1"}}
	if _, out, _ := w.run("cycle", "as", "--ask-stage"); out != "asked tas-impl to propose a stage\n" ||
		!m.Has("prompt tas-impl | The user asks you to propose the stage of this task.") {
		t.Errorf("asked: %q %v", out, m.Calls)
	}
	m.Fail = map[string]error{"Prompt": context.DeadlineExceeded}
	if _, out, _ := w.run("cycle", "as", "--ask-stage"); out != "could not reach tas-impl\n" {
		t.Errorf("unreachable: %q", out)
	}
	if code, _, _ := w.run("cycle", "as", "--ask-stage", "--watch"); code == 0 {
		t.Error("--ask-stage with --watch")
	}
}
