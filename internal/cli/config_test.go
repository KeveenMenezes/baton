package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestConfigCommand(t *testing.T) {
	cfg := t.TempDir()
	_, run := fixture(t, map[string]string{"XDG_CONFIG_HOME": cfg, "HOME": "/h", "TASK_MODEL_reviewer": "opus"})
	file := filepath.Join(cfg, "baton", "config.toml")
	if code, out, _ := run("config", "path"); code != 0 || strings.TrimSpace(out) != file {
		t.Fatalf("path: %d %q", code, out)
	}
	if code, out, _ := run("config", "check"); code != 0 || !strings.Contains(out, "no config file") {
		t.Fatalf("check without a file: %d %q", code, out)
	}
	if code, out, errw := run("config", "init"); code != 0 || !strings.Contains(out, "wrote "+file) {
		t.Fatalf("init: %d %q %q", code, out, errw)
	}
	if code, _, errw := run("config", "init"); code != 1 || !strings.Contains(errw, "already exists") {
		t.Fatalf("second init: %d %q", code, errw)
	}
	if code, out, _ := run("config", "check"); code != 0 || !strings.Contains(out, file+": ok (1 spaces, 0 preflight checks)") {
		t.Fatalf("check: %d %q", code, out)
	}
	// the fixture's BATON_ROOTS wins over the template's space; the env's model over the file
	code, out, _ := run("config", "show")
	if code != 0 || !strings.Contains(out, "# "+file) || !regexpLine(out, "spaces", "env BATON_ROOTS") ||
		!regexpLine(out, "roles.reviewer.model", "env TASK_MODEL_reviewer") || !regexpLine(out, "mux", "default") {
		t.Fatalf("show: %d\n%s", code, out)
	}
	if code, _, errw := run("config", "nope"); code != 1 || !strings.Contains(errw, "usage: task config") {
		t.Fatalf("usage: %d %q", code, errw)
	}
}

func TestBrokenConfigStopsCommands(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(cfg, []byte("[[spaces]]\nroot = \"/a\"\ntracker = \"jira\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, run := fixture(t, map[string]string{"BATON_CONFIG": cfg})
	for _, args := range [][]string{{"config", "check"}, {"config", "show"}, {"log", ".", "x"}} {
		if code, _, errw := run(args...); code != 1 || !strings.Contains(errw, cfg) || !strings.Contains(errw, `tracker = "jira"`) {
			t.Errorf("%v: %d %q", args, code, errw)
		}
	}
}

func TestConfigSpacesWithoutRoots(t *testing.T) {
	dir, run := fixture(t, nil)
	root := filepath.Dir(dir)
	cfg := filepath.Join(t.TempDir(), "c.toml")
	toml := "[[spaces]]\nname = \"acme\"\nroot = \"" + root + "\"\n"
	if err := os.WriteFile(cfg, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	saved := host.Getenv
	host.Getenv = func(k string) string {
		switch k {
		case "BATON_ROOTS":
			return ""
		case "BATON_CONFIG":
			return cfg
		}
		return saved(k)
	}
	code, out, _ := run("config", "show")
	if code != 0 || !regexpLine(out, "spaces", "file") || !strings.Contains(out, "acme="+root) {
		t.Fatalf("show: %d\n%s", code, out)
	}
	// t1 is found by id only in the file's root
	if code, _, errw := run("log", "t1", "from the file's root"); code != 0 || !strings.Contains(taskNote(t, dir), "from the file's root") {
		t.Fatalf("log by id: %d %q", code, errw)
	}
}

// regexpLine says whether a show line for key ends with "# source".
func regexpLine(out, key, source string) bool {
	for _, l := range strings.Split(out, "\n") {
		if f := strings.Fields(l); len(f) > 0 && f[0] == key && strings.HasSuffix(l, "# "+source) {
			return true
		}
	}
	return false
}

// config spaces: what the scripts around baton read (a space's repos folder, its inbox) without parsing the file.
func TestConfigSpacesList(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "c.toml")
	body := "[[spaces]]\nname = \"acme\"\nroot = \"/w/tasks\"\nrepos = \"/w/projects\"\ninbox = \"/w/In.md\"\ntracker = \"none\"\n" +
		"[[spaces]]\nname = \"personal\"\nroot = \"/p/tasks\"\nnotes = \"/p/notes\"\n"
	if err := os.WriteFile(cfg, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, run := fixture(t, map[string]string{"BATON_CONFIG": cfg, "HOME": "/h"})
	saved := host.Getenv
	host.Getenv = func(k string) string {
		if k == "BATON_ROOTS" {
			return ""
		}
		return saved(k)
	}
	out := must(t)(run("config", "spaces", "--json"))
	var rows []spaceRow
	if err := json.Unmarshal([]byte(out), &rows); err != nil || len(rows) != 2 {
		t.Fatalf("%v %q", err, out)
	}
	want := []spaceRow{{"acme", "/w/tasks", "", "/w/projects", "none", "feature", "/w/In.md"},
		{"personal", "/p/tasks", "/p/notes", "", "github", "feat", "/p/Inbox.md"}}
	if !reflect.DeepEqual(rows, want) {
		t.Errorf("got %+v\nwant %+v", rows, want)
	}
	if out := must(t)(run("config", "spaces")); !strings.Contains(out, "acme") || !strings.Contains(out, "/p/notes") {
		t.Errorf("table %q", out)
	}
}
