package cli

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The hooks' cases: each runs on a world of its own (hookWorld) and its golden in testdata/hooks/ holds what the hook
// printed and the files it left. The goldens were recorded from the bash hooks (dotfiles task/hooks, retired: in the
// dotfiles' history), so the port gives the same for the same input; to record them again, from a dotfiles checkout
// before the bash went:
//
//	go test ./internal/cli -run TestHooksPorted -args -hooks-bash=<that checkout>/task/hooks
//
// (needs bash, jq, perl, python3 and git; TASK_BATON=0 keeps memory.py, so the Go side is checked against the
// Python one). The broken-config case is Go's only (the bash asks a baton binary): -hooks-go-only records it.
var (
	hooksBash   = flag.String("hooks-bash", "", "record the hooks' goldens from these bash hooks (dotfiles task/hooks)")
	hooksGoOnly = flag.Bool("hooks-go-only", false, "record the goldens of the Go-only hook cases from the Go hooks")
)

const hookTaskMD = `---
title: "t1"
stage: build
epic: e1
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

const hookVaultMD = `---
title: "t2"
stage: check
epic: "[[e2]]"
tags: [task]
---
# t2

## Context
A vault task.

## Next step
Review.

## Log
- 2026-12-12 10:00 created
`

const hookEpicMD = `# %s · Environment

## Goal

Make every task run in Go,
with one binary.

Not this paragraph.

## Tasks
- t1

## Shared decisions
- 2026-12-01 check = reviewer only.

## Log
- 2026-12-01 created
`

// hookWorld lays out, under root: code/t1 (an old-layout task of epic e1, at code/_epics/e1, with a git repository
// code/t1/repo on feature/x) and code/t2 (a code folder whose CLAUDE.md names its note vault/tasks/t2/t2.md, of the
// vault epic e2).
func hookWorld(t *testing.T, root string) {
	t.Helper()
	files := map[string]string{
		"code/t1/TASK.md":                 hookTaskMD,
		"code/t1/.task/state.json":        `{"rounds": 1, "plan_approved": true, "check": "yes"}`,
		"code/_epics/e1/EPIC.md":          fmt.Sprintf(hookEpicMD, "e1"),
		"code/t2/CLAUDE.md":               "# Task t2\n\n" + "The note is `" + filepath.Join(root, "vault/tasks/t2/t2.md") + "` (in the notes vault, outside this folder): the SessionStart hook brings it in at\nevery start; read and edit it there.\n",
		"vault/tasks/t2/t2.md":            hookVaultMD,
		"vault/tasks/t2/.task/state.json": `{"rounds": 0, "plan_approved": true, "check": "yes", "check_phase": "review"}`,
		"vault/epics/e2/e2.md":            fmt.Sprintf(hookEpicMD, "e2"),
		"code/_epics/e1/.task/.keep":      "",
	}
	for p, s := range files {
		p = filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo := filepath.Join(root, "code/t1/repo")
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t",
			"-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	git("init", "-q", "-b", "feature/x")
	git("commit", "-q", "--allow-empty", "-m", "x")
}

type hookCase struct {
	name, hook string   // the golden's name; session-start, post-tool or stop
	inputs     []string // one run each, $ROOT replaced
	env        map[string]string
	prep       func(t *testing.T, root string)
	files      []string // what the golden keeps, under root (a folder: its file names)
	goOnly     bool
}

var bashScript = map[string]string{"session-start": "session-start.sh", "post-tool": "post-tool.sh", "stop": "stop-reminder.sh"}

func hookJSON(in map[string]any) string {
	b, _ := json.Marshal(in)
	return string(b)
}

func bashCmd(cwd, cmd, stdout string) string {
	return hookJSON(map[string]any{"cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd},
		"tool_response": map[string]any{"stdout": stdout, "stderr": "", "interrupted": false}})
}

func hookCases() []hookCase {
	t1, t2 := "$ROOT/code/t1", "$ROOT/code/t2"
	note1, autolog1, ls1 := "code/t1/TASK.md", "code/t1/.task/autolog.json", "code/t1/.task"
	ss := func(cwd, source string) string { return fmt.Sprintf(`{"cwd":%q,"source":%q}`, cwd, source) }
	stop := `{"cwd":"$ROOT/code/t1","stop_hook_active":false}`
	return []hookCase{
		{name: "session-start-old", hook: "session-start", inputs: []string{ss(t1, "startup")}},
		{name: "session-start-old-subfolder", hook: "session-start", inputs: []string{`{"cwd":"$ROOT/code/t1/repo"}`}},
		{name: "session-start-old-compact", hook: "session-start", inputs: []string{ss(t1, "compact")}},
		{name: "session-start-vault", hook: "session-start", inputs: []string{ss(t2, "startup")}},
		{name: "session-start-vault-compact", hook: "session-start", inputs: []string{ss(t2, "compact")}},
		{name: "session-start-vault-from-project", hook: "session-start", inputs: []string{ss("$ROOT/vault/tasks/t2", "resume")},
			env: map[string]string{"CLAUDE_PROJECT_DIR": "$ROOT/code/t2"}},
		{name: "session-start-old-epic", hook: "session-start", inputs: []string{ss("$ROOT/code/_epics/e1", "startup"), ss("$ROOT/code/_epics/e1", "compact")}},
		{name: "session-start-no-epic-no-state", hook: "session-start", inputs: []string{ss(t1, "startup")},
			prep: func(t *testing.T, root string) {
				rewrite(t, filepath.Join(root, note1), func(s string) string { return strings.Replace(s, "epic: e1\n", "", 1) })
				must0(t, os.Remove(filepath.Join(root, "code/t1/.task/state.json")))
			}},
		{name: "session-start-outside", hook: "session-start", inputs: []string{ss("$ROOT", "startup")}},
		{name: "post-tool-push", hook: "post-tool", files: []string{note1, autolog1},
			inputs: []string{
				bashCmd(t1, "cd repo && git push -u origin feature/x", "To github.com:o/r.git"),
				bashCmd(t1, "git -C repo push", ""), // the same line: written once
				bashCmd(t1, "git push --dry-run", ""),
				bashCmd(t1, "git -C repo push", "Everything up-to-date"),
			}},
		{name: "post-tool-pr-and-tests", hook: "post-tool", files: []string{note1, autolog1},
			inputs: []string{
				bashCmd(t1, "gh pr create --fill", "https://github.com/o/r/pull/7\n"),
				bashCmd(t1, "cd repo && go test ./... 2>&1 | tail -3", "ok  x 0.1s"),
				bashCmd(t1, "go test ./...", "--- FAIL: TestX\nFAIL"),
				bashCmd(t1, "make check", "all good"), // no repo at the task folder
				bashCmd("$ROOT/code/t1", `echo "go test"`, ""),
				hookJSON(map[string]any{"cwd": t1, "tool_name": "Bash", "tool_input": map[string]any{"command": "npm test"},
					"tool_response": map[string]any{"stdout": "", "stderr": "", "interrupted": true}}),
			}},
		{name: "post-tool-edit-note", hook: "post-tool", files: []string{note1},
			env: map[string]string{"TASK_MD_MAX_KB": "1", "TASK_LOG_KEEP": "2", "BATON_LOG_KEEP": "2"},
			prep: func(t *testing.T, root string) {
				rewrite(t, filepath.Join(root, note1), func(s string) string {
					return strings.Replace(s, "A task.\n", "A task.\n"+strings.Repeat("A long line of context to pass the limit.\n", 30), 1) +
						"- 2026-12-12 11:00 two\n- 2026-12-12 12:00 three\n- 2026-12-12 13:00 four\n"
				})
				must0(t, os.WriteFile(filepath.Join(root, "code/t1/LOG.md"), []byte("# t1 · Log\n"), 0o644))
			},
			inputs: []string{
				`{"cwd":"$ROOT/code/t1","tool_name":"Edit","tool_input":{"file_path":"TASK.md"},"tool_response":{}}`,
				`{"cwd":"$ROOT/code/t1","tool_name":"Write","tool_input":{"file_path":"$ROOT/code/t1/repo/TASK.md"},"tool_response":{}}`,
			}},
		{name: "post-tool-edit-vault-note", hook: "post-tool", files: []string{"vault/tasks/t2/t2.md"},
			inputs: []string{`{"cwd":"$ROOT/code/t2","tool_name":"Edit","tool_input":{"file_path":"$ROOT/vault/tasks/t2/t2.md"},"tool_response":{}}`}},
		{name: "post-tool-off", hook: "post-tool", files: []string{note1}, env: map[string]string{"TASK_POST_HOOK": "off"},
			inputs: []string{bashCmd(t1, "git -C repo push", "")}},
		{name: "stop-once-per-stage", hook: "stop", files: []string{note1, ls1},
			inputs: []string{stop, stop, `{"cwd":"$ROOT/code/t1","stop_hook_active":true}`}},
		{name: "stop-map-and-lint", hook: "stop", files: []string{ls1}, env: map[string]string{"TASK_MD_MAX_KB": "1"},
			prep: func(t *testing.T, root string) {
				must0(t, os.WriteFile(filepath.Join(root, "code/t1/.task/map.json"), []byte(`{"nodes":[],"edges":[]}`), 0o644))
				rewrite(t, filepath.Join(root, note1), func(s string) string {
					return strings.Replace(s, "A task.\n", "A task.\n"+strings.Repeat("A long line of context to pass the limit.\n", 30), 1)
				})
			},
			inputs: []string{stop}},
		{name: "stop-no-stage", hook: "stop", files: []string{ls1},
			prep: func(t *testing.T, root string) {
				rewrite(t, filepath.Join(root, note1), func(s string) string { return strings.Replace(s, "stage: build\n", "", 1) })
			},
			inputs: []string{stop}},
		{name: "stop-done", hook: "stop", files: []string{ls1},
			prep: func(t *testing.T, root string) {
				rewrite(t, filepath.Join(root, note1), func(s string) string { return strings.Replace(s, "stage: build", "stage: done", 1) })
			},
			inputs: []string{stop}},
		{name: "stop-vault", hook: "stop", files: []string{"vault/tasks/t2/t2.md", "vault/tasks/t2/.task"},
			inputs: []string{`{"cwd":"$ROOT/code/t2"}`}},
		{name: "stop-epic", hook: "stop", inputs: []string{`{"cwd":"$ROOT/code/_epics/e1"}`}},
		{name: "stop-config-broken", hook: "stop", files: []string{ls1}, goOnly: true,
			env: map[string]string{"BATON_CONFIG": "$ROOT/config.toml"},
			prep: func(t *testing.T, root string) {
				must0(t, os.WriteFile(filepath.Join(root, "config.toml"), []byte("[[spaces]\n"), 0o644))
			},
			inputs: []string{stop, stop}},
	}
}

func rewrite(t *testing.T, p string, fn func(string) string) {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	must0(t, os.WriteFile(p, []byte(fn(string(b))), 0o644))
}

func must0(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var (
	stampRx = regexp.MustCompile(`\d{4}-\d{2}-\d{2} \d{2}:\d{2}`)
	shaRx   = regexp.MustCompile(`@[0-9a-f]{7}\b`)
)

// hookGolden is what a case leaves: the hook's output per run, then the files it keeps (paths under $ROOT, the Log's
// times and the commits' shas made the same on every run).
func hookGolden(t *testing.T, root string, c hookCase, outs []string) string {
	t.Helper()
	var b strings.Builder
	for i, o := range outs {
		fmt.Fprintf(&b, "== run %d ==\n%s", i+1, o)
	}
	for _, f := range c.files {
		p := filepath.Join(root, f)
		fi, err := os.Stat(p)
		switch {
		case err != nil:
			fmt.Fprintf(&b, "== %s ==\n(none)\n", f)
		case fi.IsDir():
			ents, _ := os.ReadDir(p)
			var names []string
			for _, e := range ents {
				if !strings.HasSuffix(e.Name(), ".lock") && !strings.HasPrefix(e.Name(), ".") {
					names = append(names, e.Name())
				}
			}
			fmt.Fprintf(&b, "== %s/ ==\n%s\n", f, strings.Join(names, "\n"))
		default:
			s, _ := os.ReadFile(p)
			if strings.HasSuffix(f, ".json") { // jq keeps the order keys came in, Go sorts them
				var m map[string]any
				if json.Unmarshal(s, &m) == nil {
					s, _ = json.MarshalIndent(m, "", "  ")
					s = append(s, '\n')
				}
			}
			fmt.Fprintf(&b, "== %s ==\n%s", f, s)
		}
	}
	out := b.String()
	if r, err := filepath.EvalSymlinks(root); err == nil && r != root {
		out = strings.ReplaceAll(out, r, "$ROOT")
	}
	out = strings.ReplaceAll(out, root, "$ROOT")
	out = stampRx.ReplaceAllString(out, "YYYY-MM-DD hh:mm")
	return shaRx.ReplaceAllString(out, "@SHA")
}

func TestHooksPorted(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, c := range hookCases() {
		t.Run(c.name, func(t *testing.T) {
			root := t.TempDir()
			hookWorld(t, root)
			if c.prep != nil {
				c.prep(t, root)
			}
			sub := func(s string) string { return strings.ReplaceAll(s, "$ROOT", root) }
			golden := filepath.Join("testdata", "hooks", c.name+".golden")
			var outs []string
			if *hooksBash != "" {
				if c.goOnly {
					t.Skip("Go only")
				}
				for _, in := range c.inputs {
					outs = append(outs, runBashHook(t, root, c, sub(in), sub))
				}
				got := hookGolden(t, root, c, outs)
				must0(t, os.MkdirAll(filepath.Dir(golden), 0o755))
				must0(t, os.WriteFile(golden, []byte(got), 0o644))
				return
			}
			vars := map[string]string{"HOME": filepath.Join(root, "home"), "BATON_ROOTS": filepath.Join(root, "code"),
				"BATON_NOTES": filepath.Join(root, "vault"), "BATON_PROG": "baton"}
			for k, v := range c.env {
				vars[k] = sub(v)
			}
			saved := host
			t.Cleanup(func() { host = saved })
			clock := time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC)
			host = Host{Getenv: func(k string) string { return vars[k] }, Getwd: func() (string, error) { return root, nil },
				Now: func() time.Time { clock = clock.Add(time.Minute); return clock }, Environ: os.Environ}
			for _, in := range c.inputs {
				host.Stdin = strings.NewReader(sub(in))
				var out, errw bytes.Buffer
				if code := Run([]string{"hook", c.hook}, &out, &errw); code != 0 || errw.Len() > 0 {
					t.Fatalf("hook %s: %d %s", c.hook, code, errw.String())
				}
				outs = append(outs, out.String())
			}
			got := hookGolden(t, root, c, outs)
			if *hooksGoOnly && c.goOnly {
				must0(t, os.WriteFile(golden, []byte(got), 0o644))
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("%s differs from the bash:\n--- got\n%s\n--- want\n%s", c.name, got, want)
			}
		})
	}
}

// runBashHook runs the bash hook of a case (recording its golden).
func runBashHook(t *testing.T, root string, c hookCase, input string, sub func(string) string) string {
	t.Helper()
	cmd := exec.Command("bash", filepath.Join(*hooksBash, bashScript[c.hook]))
	env := []string{"HOME=" + filepath.Join(root, "home"), "TASK_BATON=0", "PATH=" + os.Getenv("PATH")}
	for k, v := range c.env {
		env = append(env, k+"="+sub(v))
	}
	cmd.Env = env
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(input)
	var out, errw bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Writer(&errw)
	if err := cmd.Run(); err != nil {
		t.Fatalf("bash %s: %v %s", c.hook, err, errw.String())
	}
	return out.String()
}
