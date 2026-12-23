package assets

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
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

// The settings template: every hook line runs baton's hook; the deny rules for task close and baton close stay.
func TestSettingsTemplate(t *testing.T) {
	txt, _, err := Set{}.Template("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Settings(Render(txt, nil), SettingsOpts{AgentState: true, Binaries: []string{"/Users/me/.local/bin/task", "/Users/me/.local/bin/baton"}})
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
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
	// only the user closes a task (the ! of its agent, which no rule sees): running it is denied by name, by the
	// installed path, with variables in front and inside a compound command
	for _, c := range []string{"task close .", "baton close .", "task close 120-x --yes", "/Users/me/.local/bin/baton close .",
		"/Users/me/.local/bin/task close .", "TASK_BATON=0 task close .", "cd /x && baton close .", "(task close .)",
		"task list; task close ."} {
		if !denied(v.Permissions.Deny, c) {
			t.Errorf("not denied: %q (deny %v)", c, v.Permissions.Deny)
		}
	}
	// naming it is not running it: a search, a Log line, a commit message go through (the wide rules denied them)
	for _, c := range []string{"task list", "baton open .", "task ready . check", `grep -rn "task close" docs`,
		`task log "only the user runs task close"`, `git commit -m "docs: baton close stays denied"`} {
		if denied(v.Permissions.Deny, c) {
			t.Errorf("denied: %q", c)
		}
	}
	line := func(hook string) string { return `"${BATON_BIN:-baton}" hook ` + hook }
	want := map[string]string{
		"session-start": line("session-start"),
		"stop":          line("stop"),
		"post-tool":     line("post-tool"),
		"agent-state":   line("agent-state"),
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

var (
	subcommand = regexp.MustCompile(`&&|\|\||[;|()]`)
	leadingVar = regexp.MustCompile(`^(\w+=\S* +)+`)
)

// denied says whether a "Bash(p:*)" rule matches cmd as Claude Code's deny rules do: the prefix of any of its
// subcommands, past the variables in front. The split ignores quotes, which the cases keep free of separators.
func denied(rules []string, cmd string) bool {
	for _, sub := range subcommand.Split(cmd, -1) {
		if matches(rules, leadingVar.ReplaceAllString(strings.TrimSpace(sub), "")) {
			return true
		}
	}
	return false
}

// matches says whether one of the "Bash(p:*)" rules is cmd's prefix, at a word's end.
func matches(rules []string, cmd string) bool {
	for _, r := range rules {
		p := strings.TrimSuffix(strings.TrimPrefix(r, "Bash("), ":*)")
		if cmd == p || strings.HasPrefix(cmd, p+" ") {
			return true
		}
	}
	return false
}

// The template without the agent-state hook (mux herdr): the other hooks and the deny rules stay.
func TestSettingsWithoutAgentState(t *testing.T) {
	txt, _, err := Set{}.Template("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Settings(txt, SettingsOpts{})
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		Permissions struct{ Deny []string }
		Hooks       map[string]json.RawMessage
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	var evs []string
	for ev := range v.Hooks {
		evs = append(evs, ev)
	}
	sort.Strings(evs)
	if got := strings.Join(evs, " "); got != "PostToolUse SessionStart Stop" || strings.Contains(string(b), "agent-state") {
		t.Errorf("events %q\n%s", got, b)
	}
	if len(v.Permissions.Deny) != 2 {
		t.Errorf("deny %v", v.Permissions.Deny)
	}
	if _, err := Settings("{", SettingsOpts{}); err == nil {
		t.Error("a broken template passes")
	}
}

// The agents' settings: the same allowlist in both, with the commands an agent runs all day and none of the user's
// gates, of the ones that write to GitHub, or git (git -C <repo> would allow push --force too).
func TestAgentSettings(t *testing.T) {
	var lists []string
	for _, n := range []string{"settings-200k.json", "settings-1m.json"} {
		txt, _, err := Set{}.Role(n)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Env         map[string]string
			Permissions struct{ Allow []string }
		}
		if err := json.Unmarshal([]byte(txt), &v); err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		if got := v.Env["CLAUDE_CODE_DISABLE_1M_CONTEXT"] == "1"; got != (n == "settings-200k.json") {
			t.Errorf("%s: 1M disabled %v", n, got)
		}
		allow := v.Permissions.Allow
		lists = append(lists, strings.Join(allow, "\n"))
		for _, c := range []string{"task status", "task ready . check --note x", "baton accept . list", "task log x",
			"go test ./...", "dotnet test", "gh pr view 7 --json state", "herdr agent read x", "herdr pane list"} {
			if !matches(allow, c) {
				t.Errorf("%s: not allowed: %q", n, c)
			}
		}
		for _, c := range []string{"task approve x", "task stage x build", "task pr .", "task pr-body .", "task close .",
			"baton approve x", "baton close .", "baton stage x build", "baton doctor hooks --apply", "git push", "git -C r push --force",
			"gh pr create", "gh api x", "herdr agent send x", "herdr pane run x", "go run ./x", "make check"} {
			if matches(allow, c) {
				t.Errorf("%s: allowed: %q", n, c)
			}
		}
	}
	if lists[0] != lists[1] {
		t.Errorf("the allowlists differ:\n%s\n--\n%s", lists[0], lists[1])
	}
}

// The hook lines run baton's hook, or the binary BATON_BIN names (the tests, a build of one's own): the bash
// hooks they fell back to are gone since Phase 5c.
func TestSettingsHookBinary(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	txt, _, err := Set{}.Template("settings.json")
	if err != nil {
		t.Fatal(err)
	}
	d := t.TempDir()
	bin := filepath.Join(d, "bin")
	for _, n := range []string{"baton", "other"} {
		write(t, filepath.Join(bin, n), "#!/bin/sh\necho "+n+" \"$@\"\n")
		if err := os.Chmod(filepath.Join(bin, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var v struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal([]byte(Render(txt, nil)), &v); err != nil {
		t.Fatal(err)
	}
	cmd := v.Hooks["SessionStart"][0].Hooks[0].Command
	for _, c := range []struct{ bin, want string }{
		{"", "baton hook session-start"},
		{filepath.Join(bin, "other"), "other hook session-start"},
	} {
		x := exec.Command(sh, "-c", cmd)
		x.Env = []string{"PATH=" + bin + ":/usr/bin:/bin"}
		if c.bin != "" {
			x.Env = append(x.Env, "BATON_BIN="+c.bin)
		}
		got, err := x.Output()
		if err != nil || strings.TrimSpace(string(got)) != c.want {
			t.Errorf("%+v: %q %v", c, got, err)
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
		{Templates, "settings.json", Embedded, "hook session-start", "ignored"},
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
	if _, ok := got["roles/implementer.local.md"]; ok || len(got) != 7+6 {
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
