package herdr

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
)

// script answers each herdr command by its first two words and records the full argument lists.
type script struct {
	answers map[string]string // "tab create" → stdout
	fail    map[string]string // "agent start" → stderr, exit 1
	calls   []string
}

func (s *script) mux() Mux {
	m := New("herdr")
	m.run = func(_ context.Context, args []string) ([]byte, []byte, error) {
		s.calls = append(s.calls, strings.Join(args, " "))
		k := strings.Join(args[:min(2, len(args))], " ")
		if e, ok := s.fail[k]; ok {
			return nil, []byte(e), errors.New("exit status 1")
		}
		return []byte(s.answers[k]), nil, nil
	}
	return m
}

func TestWriteCommands(t *testing.T) {
	ctx := context.Background()
	s := &script{answers: map[string]string{
		"tab create": `{"result":{"tab":{"tab_id":"w2:t3"},"root_pane":{"pane_id":"w2:p7"}}}`,
		"pane split": `{"result":{"pane":{"pane_id":"w2:p8"}}}`,
	}}
	m := s.mux()
	tab, pane, err := m.CreateTab(ctx, "w2", "/t/x", "review")
	if err != nil || tab != "w2:t3" || pane != "w2:p7" {
		t.Fatalf("CreateTab %q %q %v", tab, pane, err)
	}
	if p, err := m.Split(ctx, "w2:p7", "down", "/t/x", 0); err != nil || p != "w2:p8" {
		t.Fatalf("Split %q %v", p, err)
	}
	if _, err := m.Split(ctx, "w2:p1", "right", "/t/x", 0.55); err != nil {
		t.Fatal(err)
	}
	for _, err := range []error{
		m.Swap(ctx, "w2:p1", "w2:p8"),
		m.ClosePane(ctx, "w2:p7"),
		m.RenamePane(ctx, "w2:p8", "reviewer"),
		m.Report(ctx, "w2", mux.Metadata{Source: "task", Set: [][2]string{{"stage", "build"}}, Clear: []string{"needs_you"}}),
		m.Notify(ctx, "6424 ready: plan", "6424 x — y in its cycle panel", "request"),
		m.Focus(ctx, mux.Focus{Workspace: "w2", Agent: "w2:p8"}),
		m.Prompt(ctx, "t6424-rev", "brief"),
		m.RenameAgent(ctx, "w2:p8", "t6424-rev"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"tab create --workspace w2 --cwd /t/x --label review --no-focus",
		"pane split --pane w2:p7 --direction down --cwd /t/x --no-focus",
		"pane split --pane w2:p1 --direction right --cwd /t/x --no-focus --ratio 0.55",
		"pane swap --source-pane w2:p1 --target-pane w2:p8",
		"pane close w2:p7",
		"pane rename w2:p8 reviewer",
		"workspace report-metadata w2 --source task --token stage=build --clear-token needs_you",
		"notification show 6424 ready: plan --body 6424 x — y in its cycle panel --sound request",
		"workspace focus w2",
		"agent focus w2:p8",
		"agent prompt t6424-rev brief",
		"agent rename w2:p8 t6424-rev",
	}
	if strings.Join(s.calls, "\n") != strings.Join(want, "\n") {
		t.Errorf("calls:\n%s\nwant:\n%s", strings.Join(s.calls, "\n"), strings.Join(want, "\n"))
	}
}

func TestReads(t *testing.T) {
	ctx := context.Background()
	s := &script{answers: map[string]string{
		"pane list":  `{"result":{"panes":[{"pane_id":"w2:p1","tab_id":"w2:t1","workspace_id":"w2","label":"implementer","agent_status":"idle","cwd":"/a"},{"pane_id":"w2:p2","tab_id":"w2:t2","workspace_id":"w2"}]}}`,
		"tab list":   `{"result":{"tabs":[{"tab_id":"w2:t1","label":"dev","workspace_id":"w2"}]}}`,
		"pane get":   `{"result":{"pane":{"pane_id":"w2:p1","tab_id":"w2:t1","agent_status":"working"}}}`,
		"agent get":  `{"result":{"agent":{"pane_id":"w2:p1","name":"t1-impl","agent_status":"idle","cwd":"/a","foreground_cwd":"/b","agent_session":{"value":"u1"}}}}`,
		"agent list": `{"result":{"agents":[]}}`,
	}}
	m := s.mux()
	ps, err := m.Panes(ctx, "w2")
	if err != nil || len(ps) != 2 || ps[0].Label != "implementer" || ps[0].AgentStatus != "idle" || ps[0].Cwd != "/a" || ps[1].TabID != "w2:t2" {
		t.Fatalf("Panes %+v %v", ps, err)
	}
	ts, err := m.Tabs(ctx, "w2")
	if err != nil || len(ts) != 1 || ts[0].Label != "dev" {
		t.Fatalf("Tabs %+v %v", ts, err)
	}
	if p, err := m.Pane(ctx, "w2:p1"); err != nil || p.AgentStatus != "working" || p.TabID != "w2:t1" {
		t.Fatalf("Pane %+v %v", p, err)
	}
	a, ok, err := m.Agent(ctx, "t1-impl")
	if err != nil || !ok || a.Session != "u1" || a.Cwd != "/b" || a.PaneID != "w2:p1" {
		t.Fatalf("Agent %+v %v %v", a, ok, err)
	}
}

// herdr exits non-zero for an unknown agent: not found, no error (the bash `hj agent get … || true`).
func TestAgentMissing(t *testing.T) {
	s := &script{fail: map[string]string{"agent get": `{"error":{"message":"agent not found"}}`}}
	if _, ok, err := s.mux().Agent(context.Background(), "x"); ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
}

// The waits of role_up (dotfiles task/epic.sh): a shell still loading and an agent on its trust prompt.
func TestStartAgentErrors(t *testing.T) {
	ctx := context.Background()
	start := mux.Start{Name: "t1-impl", Kind: "claude", Pane: "w2:p1", Args: []string{"--session-id", "u1"}}
	cases := []struct {
		name, out, errOut string
		fail              bool
		want              error
		msg               string
	}{
		{name: "ok", out: `{"result":{"agent":{"pane_id":"w2:p1"}}}`},
		{name: "shell", errOut: "pane w2:p1 is not an available shell", fail: true, want: mux.ErrShellLoading},
		{name: "trust", out: `{"error":{"code":"agent_not_ready","message":"waiting"}}`, fail: true, want: mux.ErrAgentNotReady},
		{name: "other", out: `{"error":{"code":"x","message":"no such pane"}}`, fail: true, msg: "no such pane"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got []string
			m := New("herdr")
			m.run = func(_ context.Context, args []string) ([]byte, []byte, error) {
				got = args
				if c.fail {
					return []byte(c.out), []byte(c.errOut), errors.New("exit status 1")
				}
				return []byte(c.out), nil, nil
			}
			err := m.StartAgent(ctx, start)
			if strings.Join(got, " ") != "agent start t1-impl --kind claude --pane w2:p1 --timeout 60000 -- --session-id u1" {
				t.Errorf("args %q", got)
			}
			switch {
			case c.want != nil && !errors.Is(err, c.want):
				t.Errorf("err %v, want %v", err, c.want)
			case c.msg != "" && (err == nil || err.Error() != c.msg):
				t.Errorf("err %v, want %q", err, c.msg)
			case c.want == nil && c.msg == "" && err != nil:
				t.Errorf("err %v", err)
			}
		})
	}
}
