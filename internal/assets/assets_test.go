package assets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEmbedded(t *testing.T) {
	var s Set
	for _, r := range []string{"controller", "implementer", "reviewer", "tester"} {
		txt, src, err := s.Role(r)
		if err != nil || src != Embedded || !strings.HasPrefix(txt, "# Role: ") {
			t.Errorf("%s: %v %s %.30q", r, err, src, txt)
		}
	}
	if txt, _, err := s.Role("settings-200k.json"); err != nil || !json.Valid([]byte(txt)) {
		t.Errorf("settings-200k.json: %v %q", err, txt)
	}
	for _, n := range []string{"TASK.md", "EPIC.md", "CLAUDE-task.md", "CLAUDE-epic.md", "settings.json", "epic-tasks.base.md"} {
		if _, src, err := s.Template(n); err != nil || src != Embedded {
			t.Errorf("%s: %v %s", n, err, src)
		}
	}
	if _, _, err := s.Role("nobody"); err == nil {
		t.Error("an unknown role")
	}
	if _, _, err := s.Template("../roles/tester.md"); err == nil {
		t.Error("a path for a name")
	}
}

// The settings template works with and without baton (until the bash task is retired): every hook line runs
// baton's hook when baton is in PATH, else the bash one; the deny rule for task close stays.
func TestSettingsTemplate(t *testing.T) {
	txt, _, err := Set{}.Template("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	out := Render(txt, map[string]string{"HOOK": "/d/s.sh", "STOP_HOOK": "/d/stop.sh", "POST_HOOK": "/d/post.sh", "STATE_HOOK": "/d/st.sh"})
	var v struct {
		Permissions struct{ Deny []string }
		Hooks       map[string][]struct {
			Matcher string
			Hooks   []struct{ Type, Command string }
		}
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || strings.Contains(out, "{{") {
		t.Fatalf("%v\n%s", err, out)
	}
	if len(v.Permissions.Deny) != 1 || v.Permissions.Deny[0] != "Bash(task close:*)" {
		t.Errorf("deny: %v", v.Permissions.Deny)
	}
	want := map[string]string{
		"session-start": "sh -c 'command -v baton >/dev/null 2>&1 && exec baton hook session-start || exec bash \"$0\"' '/d/s.sh'",
		"stop":          "sh -c 'command -v baton >/dev/null 2>&1 && exec baton hook stop || exec bash \"$0\"' '/d/stop.sh'",
		"post-tool":     "sh -c 'command -v baton >/dev/null 2>&1 && exec baton hook post-tool || exec bash \"$0\"' '/d/post.sh'",
		"agent-state":   "sh -c 'command -v baton >/dev/null 2>&1 && exec baton hook agent-state || exec bash \"$0\"' '/d/st.sh'",
	}
	seen := map[string]bool{}
	for ev, groups := range v.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				ok := false
				for k, w := range want {
					if h.Command == w {
						ok, seen[ev+" "+k] = true, true
					}
				}
				if !ok {
					t.Errorf("%s: unexpected command %q", ev, h.Command)
				}
			}
		}
	}
	for _, k := range []string{"SessionStart session-start", "SessionStart agent-state", "Stop stop", "PostToolUse post-tool",
		"PreToolUse agent-state", "SessionEnd agent-state", "Notification agent-state", "UserPromptSubmit agent-state"} {
		if !seen[k] {
			t.Errorf("missing %s", k)
		}
	}
}

func TestOverrides(t *testing.T) {
	dir := t.TempDir()
	s := Set{Dir: dir}
	write(t, filepath.Join(dir, "roles", "tester.md"), "# Role: my tester\n")
	write(t, filepath.Join(dir, "roles", "implementer.local.md"), "Also: run make lint.\n")
	write(t, filepath.Join(dir, "roles", "tester.local.md"), "And this.\n")
	write(t, filepath.Join(dir, "roles", "designer.md"), "# Role: designer\n")
	write(t, filepath.Join(dir, "templates", "TASK.md"), "# {{ID}}\n")
	write(t, filepath.Join(dir, "templates", "settings.local.md"), "ignored: not Markdown's template\n")
	cases := []struct {
		kind, name string
		src        Source
		has, not   string
	}{
		{Roles, "tester", OverrideLocal, "# Role: my tester\n\nAnd this.\n", "Role: task tester"},
		{Roles, "implementer", EmbeddedLocal, "\n\nAlso: run make lint.\n", ""},
		{Roles, "reviewer", Embedded, "# Role: ", "Also"},
		{Roles, "designer", Override, "# Role: designer", ""},
		{Templates, "TASK.md", Override, "# {{ID}}", ""},
		{Templates, "settings.json", Embedded, "baton hook", "ignored"},
	}
	for _, c := range cases {
		txt, src, err := s.read(c.kind, map[bool]string{true: c.name + ".md", false: c.name}[c.kind == Roles && !strings.Contains(c.name, ".")])
		if err != nil || src != c.src || !strings.Contains(txt, c.has) || c.not != "" && strings.Contains(txt, c.not) {
			t.Errorf("%s/%s: %v %s\n%s", c.kind, c.name, err, src, txt)
		}
	}
	items, err := s.Sources("")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Item{}
	for _, it := range items {
		got[it.Kind+"/"+it.Name] = it
	}
	if it := got["roles/designer.md"]; it.Source != Override || it.Path != filepath.Join(dir, "roles", "designer.md") {
		t.Errorf("designer: %+v", it)
	}
	if it := got["roles/implementer.md"]; it.Source != EmbeddedLocal || it.Path != filepath.Join(dir, "roles", "implementer.local.md") {
		t.Errorf("implementer: %+v", it)
	}
	if _, ok := got["roles/implementer.local.md"]; ok || len(got) != 6+6 {
		t.Errorf("sources: %v", got)
	}
	// TASK_ROLES_DIR: the roles are that folder's
	env := t.TempDir()
	write(t, filepath.Join(env, "implementer.md"), "x")
	items, err = s.Sources(env)
	if err != nil || items[0] != (Item{Kind: Roles, Name: "implementer.md", Source: RolesEnv, Path: filepath.Join(env, "implementer.md")}) ||
		len(items) != 1+6 {
		t.Errorf("TASK_ROLES_DIR: %v %+v", err, items)
	}
}

func TestMaterialize(t *testing.T) {
	over, state := t.TempDir(), filepath.Join(t.TempDir(), "roles")
	s := Set{Dir: over}
	write(t, filepath.Join(over, "roles", "tester.local.md"), "Local line.\n")
	d, err := s.Materialize(state)
	if err != nil || d != state {
		t.Fatal(d, err)
	}
	for _, n := range []string{"controller.md", "implementer.md", "reviewer.md", "tester.md", "settings-200k.json"} {
		b, err := os.ReadFile(filepath.Join(state, n))
		want, _, _ := s.read(Roles, n)
		if err != nil || string(b) != want {
			t.Errorf("%s: %v", n, err)
		}
	}
	// unchanged: not rewritten (its mtime stays); changed: rewritten
	old := time.Now().Add(-time.Hour)
	for _, n := range []string{"tester.md", "reviewer.md"} {
		if err := os.Chtimes(filepath.Join(state, n), old, old); err != nil {
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(over, "roles", "tester.local.md"), "Another line.\n")
	if _, err := s.Materialize(state); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(filepath.Join(state, "reviewer.md")); fi.ModTime().Sub(old).Abs() > time.Second {
		t.Errorf("reviewer.md rewritten: %v", fi.ModTime())
	}
	if b, _ := os.ReadFile(filepath.Join(state, "tester.md")); !strings.HasSuffix(string(b), "\n\nAnother line.\n") {
		t.Errorf("tester.md not rewritten:\n%s", b)
	}
	if left, _ := filepath.Glob(filepath.Join(state, ".*")); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	if _, err := s.Materialize(""); err == nil {
		t.Error("no state folder")
	}
}

func TestStateDir(t *testing.T) {
	cases := []struct {
		vars map[string]string
		want string
	}{
		{map[string]string{"BATON_STATE_DIR": "/s", "XDG_STATE_HOME": "/x", "HOME": "/h"}, "/s/roles"},
		{map[string]string{"XDG_STATE_HOME": "/x", "HOME": "/h"}, "/x/baton/roles"},
		{map[string]string{"XDG_STATE_HOME": "rel", "HOME": "/h"}, "/h/.local/state/baton/roles"},
		{map[string]string{}, ""},
	}
	for _, c := range cases {
		if got := StateDir(func(k string) string { return c.vars[k] }); got != c.want {
			t.Errorf("%v: %q, want %q", c.vars, got, c.want)
		}
	}
}

func TestRender(t *testing.T) {
	if got := Render("{{A}} and {{B}}, {{A}}; {{C}}", map[string]string{"A": "x", "B": "y"}); got != "x and y, x; {{C}}" {
		t.Error(got)
	}
}
