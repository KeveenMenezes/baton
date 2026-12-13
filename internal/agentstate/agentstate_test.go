package agentstate

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNext(t *testing.T) {
	cases := []struct {
		name string
		ev   Event
		prev string
		want string
		ch   Change
	}{
		{"session start", Event{Name: "SessionStart"}, "", Idle, Set},
		{"prompt", Event{Name: "UserPromptSubmit"}, Idle, Working, Set},
		{"tool", Event{Name: "PreToolUse"}, Idle, Working, Set},
		{"tool done, after a permission", Event{Name: "PostToolUse"}, Blocked, Working, Set},
		{"stop", Event{Name: "Stop"}, Working, Idle, Set},
		{"permission prompt", Event{Name: "Notification", NotificationType: "permission_prompt"}, Working, Blocked, Set},
		{"question", Event{Name: "Notification", NotificationType: "elicitation_dialog"}, Working, Blocked, Set},
		{"permission request", Event{Name: "PermissionRequest"}, Working, Blocked, Set},
		{"idle prompt", Event{Name: "Notification", NotificationType: "idle_prompt"}, Blocked, Idle, Set},
		{"other notification", Event{Name: "Notification", NotificationType: "auth_success"}, Working, Working, Keep},
		{"old notification: permission", Event{Name: "Notification", Message: "Claude needs your permission to use Bash"}, Working, Blocked, Set},
		{"old notification: waiting", Event{Name: "Notification", Message: "Claude is waiting for your input"}, Blocked, Idle, Set},
		{"old notification: other", Event{Name: "Notification", Message: "hello"}, Working, Working, Keep},
		{"subagent stop", Event{Name: "SubagentStop"}, Working, Working, Keep},
		{"pre compact", Event{Name: "PreCompact"}, Working, Working, Keep},
		{"session end", Event{Name: "SessionEnd"}, Idle, "", Remove},
	}
	for _, c := range cases {
		got, ch := Next(c.ev, c.prev)
		if got != c.want || ch != c.ch {
			t.Errorf("%s: Next = %q, %v; want %q, %v", c.name, got, ch, c.want, c.ch)
		}
	}
}

func TestDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"HOME": "/h"}, "/h/.local/state/baton/agents"},
		{map[string]string{"HOME": "/h", "XDG_STATE_HOME": "/x"}, "/x/baton/agents"},
		{map[string]string{"HOME": "/h", "XDG_STATE_HOME": "relative"}, "/h/.local/state/baton/agents"},
		{map[string]string{"HOME": "/h", "XDG_STATE_HOME": "/x", "BATON_STATE_DIR": "/s"}, "/s/agents"},
		{map[string]string{}, ""}, // no home: no registry
	}
	for _, c := range cases {
		if got := Dir(env(c.env)); got != c.want {
			t.Errorf("Dir(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestWhereFrom(t *testing.T) {
	m := map[string]string{"TMUX": "/tmp/tmux-501/baton,123,0", "TMUX_PANE": "%4", "BATON_AGENT": "t1-impl"}
	w := WhereFrom(func(k string) string { return m[k] })
	if w != (Where{Pane: "%4", Tmux: "/tmp/tmux-501/baton,123", Name: "t1-impl"}) {
		t.Fatalf("WhereFrom = %+v", w)
	}
}

func TestRegistry(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	r := Registry{Dir: filepath.Join(t.TempDir(), "agents"), Now: func() time.Time { return now }}
	if es, err := r.List(); err != nil || len(es) != 0 {
		t.Fatalf("empty registry: %v %v", es, err)
	}
	w := Where{Pane: "%1", Tmux: "/s", Name: "t1-impl"}
	steps := []struct {
		ev   Event
		w    Where
		want string // "" when removed
	}{
		{Event{Name: "SessionStart", Session: "s1", Cwd: "/t/t1"}, w, Idle},
		{Event{Name: "UserPromptSubmit", Session: "s1", Cwd: "/t/t1"}, w, Working},
		{Event{Name: "Notification", Session: "s1", NotificationType: "permission_prompt"}, Where{Pane: "%1"}, Blocked},
		{Event{Name: "PostToolUse", Session: "s1", Cwd: "/t/t1"}, w, Working},
		{Event{Name: "SubagentStop", Session: "s1"}, w, Working},
		{Event{Name: "Stop", Session: "s1", Cwd: "/t/t1"}, w, Idle},
	}
	for i, s := range steps {
		now = now.Add(time.Minute)
		if err := r.Apply(s.ev, s.w); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
		e, err := r.Get("s1")
		if err != nil || e.Status != s.want {
			t.Fatalf("step %d (%s): %+v %v, want %s", i, s.ev.Name, e, err, s.want)
		}
		// a Notification carries no cwd and no name of its own: the entry keeps them
		if e.Cwd != "/t/t1" || e.Name != "t1-impl" {
			t.Fatalf("step %d: lost cwd or name: %+v", i, e)
		}
	}
	now = now.Add(time.Minute)
	if err := r.Apply(Event{Name: "SessionStart", Session: "s2", Cwd: "/t/t2"}, Where{}); err != nil {
		t.Fatal(err)
	}
	es, _ := r.List()
	if len(es) != 2 || es[0].Session != "s2" || es[1].Session != "s1" {
		t.Fatalf("List: newest first: %+v", es)
	}
	// no temp files are left, and nothing outside the folder is written
	files, _ := os.ReadDir(r.Dir)
	if len(files) != 2 {
		t.Fatalf("files: %v", files)
	}
	if err := r.Apply(Event{Name: "SessionEnd", Session: "s1"}, w); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Get("s1"); !os.IsNotExist(err) {
		t.Fatalf("SessionEnd keeps the entry: %v", err)
	}
	if err := r.Apply(Event{Name: "SessionEnd", Session: "s1"}, w); err != nil {
		t.Fatalf("SessionEnd twice: %v", err)
	}
	if err := r.Forget("s2"); err != nil {
		t.Fatal(err)
	}
	if es, _ := r.List(); len(es) != 0 {
		t.Fatalf("after Forget: %+v", es)
	}
}

func TestApplyIgnoresBadSessions(t *testing.T) {
	r := Registry{Dir: t.TempDir()}
	for _, s := range []string{"", "../x", "a/b", "x y"} {
		if err := r.Apply(Event{Name: "SessionStart", Session: s}, Where{}); err != nil {
			t.Fatalf("%q: %v", s, err)
		}
	}
	if files, _ := os.ReadDir(r.Dir); len(files) != 0 {
		t.Fatalf("wrote %v", files)
	}
	if _, err := r.Get("../x"); err == nil {
		t.Fatal("Get with a path")
	}
}

func TestListSkipsJunk(t *testing.T) {
	r := Registry{Dir: t.TempDir()}
	_ = os.WriteFile(filepath.Join(r.Dir, "bad.json"), []byte("{"), 0o600)
	_ = os.WriteFile(filepath.Join(r.Dir, ".s1.123"), []byte("{}"), 0o600)
	_ = os.WriteFile(filepath.Join(r.Dir, "notes.txt"), []byte("x"), 0o600)
	if err := r.Apply(Event{Name: "Stop", Session: "ok"}, Where{}); err != nil {
		t.Fatal(err)
	}
	es, err := r.List()
	if err != nil || len(es) != 1 || es[0].Session != "ok" {
		t.Fatalf("List: %+v %v", es, err)
	}
}


func TestNoRegistry(t *testing.T) {
	r := Registry{}
	if err := r.Apply(Event{Name: "SessionStart", Session: "s1"}, Where{}); err != nil {
		t.Fatal(err)
	}
	if es, err := r.List(); err != nil || es != nil {
		t.Fatalf("List = %v %v", es, err)
	}
}

func TestPrune(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	r := Registry{Dir: t.TempDir(), Now: func() time.Time { return now }}
	_ = r.Apply(Event{Name: "SessionStart", Session: "old"}, Where{})
	now = now.Add(8 * 24 * time.Hour)
	_ = r.Apply(Event{Name: "SessionStart", Session: "new"}, Where{})
	r.Prune(7 * 24 * time.Hour)
	if es, _ := r.List(); len(es) != 1 || es[0].Session != "new" {
		t.Fatalf("after prune: %+v", es)
	}
}

// In tmux age does not count (an agent waits on the user for days): only a server that is gone.
func TestPruneTmux(t *testing.T) {
	now := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	r := Registry{Dir: t.TempDir(), Now: func() time.Time { return now }, Alive: func(pid int) bool { return pid == 10 }}
	_ = r.Apply(Event{Name: "SessionStart", Session: "live"}, Where{Pane: "%1", Tmux: "/tmp/tmux-1/default,10"})
	_ = r.Apply(Event{Name: "SessionStart", Session: "gone"}, Where{Pane: "%1", Tmux: "/tmp/tmux-1/other,11"})
	now = now.Add(30 * 24 * time.Hour)
	r.Prune(7 * 24 * time.Hour)
	if es, _ := r.List(); len(es) != 1 || es[0].Session != "live" {
		t.Fatalf("after prune: %+v", es)
	}
	if !processAlive(os.Getpid()) || processAlive(1<<22+12345) {
		t.Error("processAlive")
	}
}
