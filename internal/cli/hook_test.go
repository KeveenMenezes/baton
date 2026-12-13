package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/agentstate"
)

func TestHookAgentState(t *testing.T) {
	state := t.TempDir()
	_, run := fixture(t, map[string]string{"BATON_STATE_DIR": state, "TMUX_PANE": "%7", "TMUX": "/tmp/tmux-1/b,9,0",
		"BATON_AGENT": "t1-implementer"})
	reg := agentstate.Registry{Dir: filepath.Join(state, "agents")}
	hook := func(event string) (int, string) {
		host.Stdin = strings.NewReader(event)
		code, _, errw := run("hook", "agent-state")
		return code, errw
	}
	if code, errw := hook(`{"hook_event_name":"UserPromptSubmit","session_id":"s1","cwd":"/t/t1"}`); code != 0 || errw != "" {
		t.Fatalf("prompt: %d %q", code, errw)
	}
	e, err := reg.Get("s1")
	if err != nil || e.Status != "working" || e.Pane != "%7" || e.Tmux != "/tmp/tmux-1/b,9" || e.Name != "t1-implementer" || e.Cwd != "/t/t1" {
		t.Fatalf("entry: %+v %v", e, err)
	}
	if code, _ := hook(`{"hook_event_name":"Notification","session_id":"s1","notification_type":"permission_prompt"}`); code != 0 {
		t.Fatal(code)
	}
	if e, _ := reg.Get("s1"); e.Status != "blocked" {
		t.Fatalf("permission: %+v", e)
	}
	// bad input never fails the agent's session
	if code, errw := hook(`not json`); code != 0 || !strings.Contains(errw, "agent-state") {
		t.Fatalf("bad input: %d %q", code, errw)
	}
	if code, _ := hook(`{"hook_event_name":"SessionEnd","session_id":"s1"}`); code != 0 {
		t.Fatal(code)
	}
	if _, err := reg.Get("s1"); err == nil {
		t.Fatal("SessionEnd kept the entry")
	}
	if code, _, errw := run("hook", "other"); code == 0 || !strings.Contains(errw, "usage") {
		t.Fatalf("usage: %d %q", code, errw)
	}
}
