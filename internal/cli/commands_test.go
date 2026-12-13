package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tui/tuitest"
)

const taskMD = `---
title: "t1"
status: active
tags: [task]
---
# t1

## Context
A task.

## Next step
Write the code.

## Log
Older entries: LOG.md.
- 2026-12-12 10:00 created
`

// fixture is one root with one task (t1), the host swapped for fakes; it returns the task folder and a runner
// that runs a command from inside it.
func fixture(t *testing.T, env map[string]string) (string, func(args ...string) (int, string, string)) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "t1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "TASK.md"), []byte(taskMD), 0o644); err != nil {
		t.Fatal(err)
	}
	// the effects go to the file, as the bash reads them, and nothing reaches a real herdr (screen_test runs them)
	vars := map[string]string{"BATON_ROOTS": root, "BATON_EFFECTS": filepath.Join(root, "effects"), "BATON_PROG": "task",
		"BATON_EFFECTS_ONLY": "1", "HERDR_BIN_PATH": filepath.Join(root, "no-herdr"),
		"BATON_WATCH_SERVICE": "launchd",                    // the same on every system (watch_test covers systemd)
		"BATON_STATE_DIR":     filepath.Join(root, "state")} // the agents' registry and the roles written out
	for k, v := range env {
		vars[k] = v
	}
	saved := host
	t.Cleanup(func() { host = saved })
	clock := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
	host = Host{
		Getenv:  func(k string) string { return vars[k] },
		Getwd:   func() (string, error) { return dir, nil },
		Now:     func() time.Time { clock = clock.Add(time.Minute); return clock },
		Stdin:   strings.NewReader(""),
		Ask:     func(string, io.Writer) bool { return vars["ANSWER"] == "y" },
		Cols:    func() int { return 0 },
		Environ: os.Environ,
		// the screens' actions run BATON_SELF (a script of the test), never the baton in PATH
		Self: func() (string, error) {
			if b := vars["BATON_SELF"]; b != "" {
				return b, nil
			}
			return filepath.Join(root, "no-baton"), nil
		},
		Screen: func(tea.Model) (tea.Model, error) { return nil, errNoTerminal },
		Append: appendLine,
		Touch:  touch,
	}
	return dir, func(args ...string) (int, string, string) {
		var out, errw bytes.Buffer
		code := Run(args, &out, &errw)
		return code, out.String(), errw.String()
	}
}

func state(t *testing.T, dir string) map[string]any {
	t.Helper()
	var m map[string]any
	b, err := os.ReadFile(filepath.Join(dir, ".task", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["stage"]; ok {
		t.Errorf("state.json keeps a stage (the note's front matter has it, ADR 0008): %v", m["stage"])
	}
	// the stage is the note's: the tests read it where it is
	if n := store.NoteIn(dir); n != "" {
		txt := readFile(filepath.Dir(n), filepath.Base(n))
		if memory.HasFrontMatter(txt, "stage") {
			if v := memory.FrontMatter(txt, "stage"); v != "" {
				m["stage"] = v
			} else {
				m["stage"] = nil
			}
		}
	}
	return m
}

func effects(t *testing.T, dir string) []string {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(filepath.Dir(dir), "effects"))
	_ = os.Remove(filepath.Join(filepath.Dir(dir), "effects"))
	return strings.Fields(strings.ReplaceAll(string(b), " ", "_"))
}

func taskNote(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "TASK.md"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// must gives a checker for a runner's result: exit 0, or the test stops; it returns stdout and stderr together.
func must(t *testing.T) func(int, string, string) string {
	return func(code int, out, errw string) string {
		t.Helper()
		if code != 0 {
			t.Fatalf("exit %d: %s%s", code, out, errw)
		}
		return out + errw
	}
}

func TestCycleThroughCommands(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)

	ok(run("stage", ".", "build"))
	if s := state(t, dir); s["stage"] != "build" {
		t.Fatalf("stage: %v", s)
	}
	if e := effects(t, dir); len(e) == 0 || !strings.Contains(e[0], "relabel") {
		t.Errorf("stage build: effects %v", e)
	}

	out := ok(run("accept", "t1", "add", "it works", "--step", "run it"))
	if strings.TrimSpace(out) != "a1" {
		t.Errorf("accept add: %q", out)
	}
	if !strings.Contains(taskNote(t, dir), "- todo a1: it works") {
		t.Errorf("the block lists the criterion:\n%s", taskNote(t, dir))
	}

	ok(run("ready", ".", "build", "--note", "plan: x", "--check", "yes: risky"))
	if r, _ := state(t, dir)["ready"].(map[string]any); r["kind"] != "plan" || r["check"] != "yes" {
		t.Fatalf("ready build: %v", r)
	}
	ok(run("approve", "."))
	s := state(t, dir)
	if s["plan_approved"] != true || s["ready"] != nil || s["check_why"] != "risky" {
		t.Fatalf("approve: %v", s)
	}

	ok(run("ready", ".", "check", "--note", "built"))
	if s := state(t, dir); s["stage"] != "check" || s["check_phase"] != "review" {
		t.Fatalf("ready check: %v", s)
	}
	effects(t, dir)

	ok(run("finding", ".", "add", "blocking", "x.go:3", "nil deref"))
	ok(run("ready", ".", "check", "--note", "review done"))
	if s := state(t, dir); s["stage"] != "build" || s["rounds"] != 1.0 {
		t.Fatalf("a blocking finding sends it back: %v", s)
	}
	ok(run("review-finding", "t1", "set", "f1", "fixed"))
	ok(run("ready", ".", "check"))
	ok(run("ready", ".", "check", "--note", "all good"))
	if s := state(t, dir); s["check_phase"] != "test" {
		t.Fatalf("review done: %v", s)
	}
	if e := strings.Join(effects(t, dir), " "); !strings.Contains(e, "start-tester") {
		t.Errorf("the tester starts through an effect: %s", e)
	}

	code, _, errw := run("approve", ".")
	if code == 0 || !strings.Contains(errw, "build") {
		t.Errorf("approve outside build: %d %q", code, errw)
	}

	log := taskNote(t, dir)
	for _, want := range []string{"review: blocking finding on x.go:3 — nil deref", "review: finding f1 fixed"} {
		if !strings.Contains(log, want) && !strings.Contains(readFile(dir, "LOG.md"), want) {
			t.Errorf("no %q in the Log", want)
		}
	}
}

func readFile(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return string(b)
}

func TestStageJSONNullsAndUnusualStep(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	out := ok(run("stage", "t1", "--json"))
	if strings.TrimSpace(out) != `{"id":"t1","stage":null,"stage_log":[],"ready":null,"rounds":0}` {
		t.Errorf("--json before any stage: %s", out)
	}
	ok(run("stage", "t1", "build"))
	out = ok(run("stage", "t1", "--json"))
	if !strings.Contains(out, `"from":null`) {
		t.Errorf("--json keeps a null from: %s", out)
	}
	// build → done is unusual: answered no, nothing changes
	code, _, errw := run("stage", "t1", "done")
	if code != 0 || !strings.Contains(errw, "stage unchanged (build)") || state(t, dir)["stage"] != "build" {
		t.Errorf("unusual step refused: %d %q", code, errw)
	}
	ok(run("stage", "t1", "done", "--yes"))
	if state(t, dir)["stage"] != "done" {
		t.Errorf("--yes moves it")
	}
	if code, _, errw := run("stage", "t1", "bogus"); code == 0 || !strings.Contains(errw, "bogus") {
		t.Errorf("bad stage: %d %q", code, errw)
	}
}

func TestMapCommand(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	ok(run("map", "t1", "add-node", "api", "service", "The API", "--summary=routes"))
	if e := effects(t, dir); len(e) != 1 || e[0] != `["t1","map-pane"]` {
		t.Errorf("add-node: effects %v", e)
	}
	ok(run("map", "t1", "add-node", "db", "data", "DB", "--status", "fazendo"))
	ok(run("map", "t1", "add-edge", "api", "db"))
	ok(run("map", "t1", "set", "db", "done"))
	out := ok(run("map", "t1", "order"))
	if !strings.Contains(out, "db") || strings.Index(out, "db") > strings.Index(out, "api") {
		t.Errorf("order: db first: %q", out)
	}
	out = ok(run("map", "t1", "show"))
	if !strings.Contains(out, `"status": "done"`) {
		t.Errorf("show: %s", out)
	}
	if !strings.Contains(taskNote(t, dir), "map: db → done") {
		t.Errorf("set is logged")
	}
	code, _, errw := run("map", "t1", "add-node", "x", "nope", "X")
	if code != 2 || !strings.Contains(errw, "argument kind: invalid choice: 'nope'") {
		t.Errorf("bad kind: %d %q", code, errw)
	}
	// the usage lines of map.py's argparse, word for word (add-edge and render have no choices to fill in)
	for args, want := range map[string]string{
		"add-node x":    "usage: task map <id> add-node [-h] [--summary SUMMARY] [--link LINK] [--status {planned,doing,done,failed}] id {external,service,data,flag,test,api} label\n",
		"add-edge x":    "usage: task map <id> add-edge [-h] from to\n",
		"set x":         "usage: task map <id> set [-h] node {planned,doing,done,failed}\n",
		"render --cols": "usage: task map <id> render [-h] [--cols COLS] [--lines LINES] [--title TITLE] [--no-color]\n",
	} {
		code, _, errw := run(append([]string{"map", "t1"}, strings.Fields(args)...)...)
		if code != 2 || !strings.HasPrefix(errw, want) {
			t.Errorf("map %s: %d %q, want the usage %q", args, code, errw, want)
		}
	}
	code, _, errw = run("map", "t1", "add-edge", "db", "api")
	if code != 1 || !strings.Contains(errw, "cycle") {
		t.Errorf("an edge that makes a cycle: %d %q", code, errw)
	}
	code, out, errw = run("map", "t1", "render", "--cols", "80", "--no-color", "--title=T")
	if code != 0 || !strings.HasPrefix(out, "T\n┌") || !strings.Contains(out, "A ──> B: A depends on B") || strings.Contains(out, "\033") {
		t.Errorf("render: %d %q %q", code, out, errw)
	}
	if code, out, _ := run("map", "t1", "render"); code != 0 || !strings.Contains(out, "\033[") {
		t.Errorf("render with colors (100 columns by default): %d %q", code, out)
	}
	if code, _, errw := run("map", "t1", "render", "--cols", "x"); code != 2 || !strings.Contains(errw, "argument --cols: invalid int value: 'x'") {
		t.Errorf("render --cols x: %d %q", code, errw)
	}
	if code, _, errw := run("map", "t1", "render", "--watch"); code == 0 || !strings.Contains(errw, "needs a terminal") {
		t.Errorf("render --watch without a terminal: %d %q", code, errw)
	}
	// the panel: the map under the task's title; it redraws when map.json changes; ? shows the legend
	var first, second, help string
	host.Screen = func(m tea.Model) (tea.Model, error) {
		m = tuitest.Drive(m, m.Init())
		first = m.View().Content
		ok(run("map", "t1", "set", "api", "doing"))
		m = tuitest.Send(m, tuitest.Key("r"))
		second = m.View().Content
		m = tuitest.Send(m, tuitest.Key("?"))
		help = m.View().Content
		return m, nil
	}
	ok(run("map", "t1", "render", "--watch"))
	if !strings.Contains(first, "t1") || !strings.Contains(first, "The API") || first == second ||
		!strings.Contains(help, "map: A ──> B = A depends on B · r redraw") {
		t.Errorf("watch:\n%s\n--\n%s\n--\n%s", first, second, help)
	}
}

func TestNotesCommands(t *testing.T) {
	dir, run := fixture(t, map[string]string{"BATON_LOG_KEEP": "2"})
	ok := must(t)
	for _, s := range []string{"one", "two", "three"} {
		ok(run("log", "t1", s))
	}
	if !strings.Contains(readFile(dir, "LOG.md"), "created") || strings.Contains(taskNote(t, dir), "created") {
		t.Errorf("the oldest entries move to LOG.md:\n%s", taskNote(t, dir))
	}
	out := ok(run("lint", "t1"))
	if !strings.HasPrefix(out, "ok ") {
		t.Errorf("lint: %q", out)
	}
	if code, out, _ := run("rotate", "--dry-run", "t1"); code != 0 || !strings.Contains(out, "TASK.md\t") {
		t.Errorf("rotate: %d %q", code, out)
	}
	ok(run("stage", "t1", "build"))
	out = ok(run("summary", "--line", dir))
	if !strings.Contains(out, "build") {
		t.Errorf("summary: %q", out)
	}
	if code, _, _ := run("summary", "--bogus", dir); code == 0 {
		t.Errorf("summary needs a mode")
	}
}

func TestListJSONWithoutFiles(t *testing.T) {
	dir, run := fixture(t, nil)
	ok := must(t)
	if out := ok(run("accept", "t1", "list", "--json")); out != "[]\n" {
		t.Errorf("accept list --json: %q", out)
	}
	if out := ok(run("finding", "t1", "list", "--json")); out != "[]\n" {
		t.Errorf("finding list --json: %q", out)
	}
	if readFile(filepath.Join(dir, ".task"), "review.json") != "[]\n" {
		t.Errorf("review-finding makes review.json, as the bash does")
	}
}
