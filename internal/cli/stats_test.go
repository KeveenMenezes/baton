package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatsCommand(t *testing.T) {
	dir, run := fixture(t, map[string]string{"TASK_CLAUDE_DIRS": filepath.Join(t.TempDir(), "none"), "HOME": "/home/x"})
	root := filepath.Dir(dir)
	code, out, errw := run("stats", "--json")
	if code != 0 || !strings.Contains(out, "\"sessions\": 0,") || !strings.Contains(out, "\"days\": 7,") || errw != "" {
		t.Errorf("stats --json: %d %q %q", code, out, errw)
	}
	code, out, _ = run("stats", "--d=2")
	if code != 0 || !strings.Contains(out, "sessions: 0 in 2 days") || !strings.Contains(out, "hours per stage: none") {
		t.Errorf("stats --d=2: %d %q", code, out)
	}
	code, _, errw = run("stats", "--save")
	saved := filepath.Join(root, "_stats", "2026-12-13.json")
	if b, err := os.ReadFile(saved); code != 0 || err != nil || !strings.HasPrefix(string(b), "{\n \"summary\": {") ||
		errw != "saved: "+saved+"\n" {
		t.Errorf("stats --save: %d %q %v", code, errw, err)
	}
	for args, msg := range map[string]string{
		"--days x":  "task stats: error: argument --days: invalid float value: 'x'",
		"--days":    "task stats: error: argument --days: expected one argument",
		"--foo bar": "task stats: error: unrecognized arguments: --foo bar",
		"--json=1":  "task stats: error: argument --json: ignored explicit argument '1'",
	} {
		code, _, errw := run(append([]string{"stats"}, strings.Fields(args)...)...)
		if code != 2 || !strings.HasPrefix(errw, "usage: task stats [-h] [--days DAYS] [--json] [--save]\n") || !strings.Contains(errw, msg) {
			t.Errorf("stats %s: %d %q", args, code, errw)
		}
	}
}
