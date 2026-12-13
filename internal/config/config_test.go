package config

import (
	"reflect"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSpaces(t *testing.T) {
	cases := []struct {
		name string
		vars map[string]string
		want []string
	}{
		{"by position", map[string]string{"BATON_ROOTS": "/w:/p:/x/third"}, []string{"work", "personal", "third"}},
		{"named", map[string]string{"BATON_ROOTS": "/w:/p", "BATON_SPACES": "wiipo:home"}, []string{"wiipo", "home"}},
		{"fewer names", map[string]string{"BATON_ROOTS": "/w:/p", "BATON_SPACES": "wiipo"}, []string{"wiipo", "personal"}},
	}
	for _, c := range cases {
		e := FromEnv(env(c.vars), Config{})
		if !reflect.DeepEqual(e.Spaces, c.want) {
			t.Errorf("%s: spaces %v, want %v", c.name, e.Spaces, c.want)
		}
	}
}

func TestClaudeDirsAndHerdr(t *testing.T) {
	e := FromEnv(env(map[string]string{"BATON_ROOTS": "/w", "HOME": "/h"}), Config{})
	if !reflect.DeepEqual(e.ClaudeDirs, []string{"/h/.claude", "/h/.claude-wiipo"}) || e.Herdr != "herdr" || e.Mux != "herdr" {
		t.Errorf("defaults: %+v", e)
	}
	e = FromEnv(env(map[string]string{"BATON_ROOTS": "/w", "TASK_CLAUDE_DIRS": "/a /b", "HERDR_BIN_PATH": "/bin/h", "BATON_MUX": "none"}), Config{})
	if !reflect.DeepEqual(e.ClaudeDirs, []string{"/a", "/b"}) || e.Herdr != "/bin/h" || e.Mux != "none" {
		t.Errorf("set: %+v", e)
	}
}

func TestScreen(t *testing.T) {
	s := FromEnv(env(map[string]string{"HOME": "/h"}), Config{}).Screen
	if s.Bash || !s.Notify || !s.Visual || s.RolesDir != "/h/dotfiles/task/roles" || s.AgentKind != "claude" || s.Window1M["reviewer"] {
		t.Errorf("defaults: %+v", s)
	}
	s = FromEnv(env(map[string]string{"HOME": "/h", "TASK_BATON_EFFECTS": "bash", "TASK_NOTIFY": "0", "TASK_VISUAL": "0",
		"TASK_DOTFILES": "/d", "TASK_MODEL_reviewer": "opus", "TASK_EFFORT_tester": "low", "TASK_1M_implementer": "1",
		"TASK_BRIEF_SUFFIX": " ok"}), Config{}).Screen
	if !s.Bash || s.Notify || s.Visual || s.RolesDir != "/d/task/roles" || s.Model["reviewer"] != "opus" ||
		s.Effort["tester"] != "low" || !s.Window1M["implementer"] || s.BriefSuffix != " ok" {
		t.Errorf("set: %+v", s)
	}
	if s := FromEnv(env(map[string]string{"TASK_ROLES_DIR": "/r", "TASK_DOTFILES": "/d"}), Config{}).Screen; s.RolesDir != "/r" {
		t.Errorf("TASK_ROLES_DIR: %q", s.RolesDir)
	}
}
