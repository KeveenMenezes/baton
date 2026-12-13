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
