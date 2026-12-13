package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
)

// doctor compact-memory: every Log into its log file (dry run with --dry-run); a note whose agent works is skipped
// unless --include-busy. Ported from cmd_compact_memory (dotfiles bin/task).
func TestDoctorCompactMemory(t *testing.T) {
	dir, run := fixture(t, map[string]string{"TASK_LOG_KEEP": "2"})
	m := &fake.Mux{}
	host.Mux = m
	ok := must(t)
	var b strings.Builder
	b.WriteString("---\ntitle: \"t1\"\nstatus: active\nsession_implementer: u1\n---\n# t1\n\n## Log\n")
	for i := 1; i <= 9; i++ {
		fmt.Fprintf(&b, "- 2026-12-0%d 10:00 entry %d\n", i, i)
	}
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	m.Agents = []mux.Agent{{PaneID: "p1", Session: "u1", Status: "working"}}
	code, out, errs := run("doctor", "compact-memory", "t1")
	if code != 0 || !strings.Contains(errs, "implementer working") || !strings.Contains(out, "total (1 files)") {
		t.Fatalf("busy: %d\n%s\n%s", code, out, errs)
	}
	out = ok(run("doctor", "compact-memory", "t1", "--dry-run", "--include-busy"))
	if !strings.Contains(out, "dry run") {
		t.Errorf("dry run:\n%s", out)
	}
	if txt, _ := os.ReadFile(filepath.Join(dir, "TASK.md")); !strings.Contains(string(txt), "entry 1\n") {
		t.Fatal("the dry run rotated")
	}
	m.Agents[0].Status = "idle"
	ok(run("doctor", "compact-memory", "t1"))
	if txt, _ := os.ReadFile(filepath.Join(dir, "TASK.md")); strings.Contains(string(txt), "entry 1\n") {
		t.Errorf("not rotated:\n%s", txt)
	}
}

// doctor migrate-stage: an empty state for the active tasks without one (dry run by default).
// Ported from cmd_migrate_stage (dotfiles task/cycle.sh).
func TestDoctorMigrateStage(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	state := filepath.Join(dir, ".task", "state.json")
	out := ok(run("doctor", "migrate-stage"))
	if !regexp.MustCompile(`t1 +stage not set`).MatchString(out) {
		t.Errorf("dry run:\n%s", out)
	}
	if _, err := os.Stat(state); err == nil {
		t.Fatal("the dry run wrote the state")
	}
	ok(run("doctor", "migrate-stage", "--apply"))
	if fi, err := os.Stat(state); err != nil || fi.Size() == 0 {
		t.Fatalf("no state written: %v", err)
	}
	if out := ok(run("doctor", "migrate-stage", "--json")); strings.TrimSpace(out) != "[]" {
		t.Errorf("again: %s", out)
	} // the bash's one-time rewrites are retired, through the old name too
	if code, _, errw := run("migrate-stage", "--to-3", "--apply"); code == 0 || !strings.Contains(errw, "retired") {
		t.Errorf("--to-3 = %d %s", code, errw)
	}
}
