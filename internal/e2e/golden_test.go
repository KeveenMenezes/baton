package e2e

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
)

// -bash records testdata/bash from the bash task instead of checking baton against it. Ported from the parity
// scripts of the dotfiles (task/tests/baton-parity.sh, its old layout and its fake herdr and gh): the bash ran with
// TASK_BATON=0, so the goldens are the bash's own behaviour, kept after the bash is gone.
var bashTask = flag.String("bash", "", "record testdata/bash from this bash task (<dotfiles>/bin/task, TASK_BATON=0)")

// step is one command of the golden scenario.
type step struct {
	name    string
	args    []string
	env     map[string]string
	herdrUp bool   // the fake herdr with a workspace, tabs and two agents
	gh      string // the fake gh's answer for this step and after (open, approved, failing, none, allow, down)
	before  func(w *goldenWorld)
	summary string // line | block | brief: the cycle summary of t1 (bash: cycle-summary.sh; baton: summary)
}

type goldenWorld struct {
	*world
	dot string // the dotfiles checkout when recording
}

// note is t1's folder: its note, Log and .task/.
func (g *goldenWorld) note() string { return filepath.Join(g.Root, "t1") }

const herdrUp = `#!/bin/sh
case "$1 $2" in
"agent list") echo '{"result":{"agents":[{"pane_id":"w1:p1","tab_id":"w1:t1","workspace_id":"w1","name":"t7-impl","agent_status":"idle","agent_session":{"value":"s-impl"}},{"pane_id":"w1:p2","tab_id":"w1:t2","workspace_id":"w1","name":"t7-rev","agent_status":"working","agent_session":{"value":"s-rev"}}]}}' ;;
"workspace list") echo '{"result":{"workspaces":[{"workspace_id":"w1","label":"7 herdr-pr","group":"E1","agent_status":"working"}]}}' ;;
"tab list") echo '{"result":{"tabs":[{"tab_id":"w1:t1","label":"7 · herdr-pr","workspace_id":"w1","agent_status":"idle"},{"tab_id":"w2:t1","label":"t1","workspace_id":"w2","agent_status":"idle"}]}}' ;;
*) echo '{"result":{}}' ;;
esac
`

const ghFake = `#!/bin/sh
[ "$1" = pr ] && [ "$2" = view ] || exit 1
case $(cat "$GH_MODE" 2>/dev/null) in
open) echo '{"number":7,"state":"OPEN","isDraft":false,"reviewDecision":"","statusCheckRollup":[{"conclusion":"SUCCESS"},{"state":"PENDING"}]}' ;;
approved) echo '{"number":7,"state":"OPEN","isDraft":false,"reviewDecision":"APPROVED","statusCheckRollup":[{"conclusion":"SUCCESS"}]}' ;;
failing) echo '{"number":7,"state":"OPEN","isDraft":true,"reviewDecision":"","statusCheckRollup":[{"conclusion":"FAILURE"},{"conclusion":"SUCCESS"}]}' ;;
none) echo 'no pull requests found for branch "feature/7-herdr-pr"' >&2; exit 1 ;;
allow) echo 'GraphQL: Although you appear to have the correct authorization credentials, the ` + "`acme`" + ` organization has an IP allow list enabled' >&2; exit 1 ;;
*) echo 'error connecting to api.github.com' >&2; exit 1 ;;
esac
`

// addPRTask brings in the epic e1 and its task 7-herdr-pr (a GitHub ticket, a worktree on its branch, two sessions).
func addPRTask(g *goldenWorld) {
	g.copyFixture("_epics", filepath.Join(g.Root, "_epics"))
	g.copyFixture("7-herdr-pr", filepath.Join(g.Root, "7-herdr-pr"))
	g.gitRepo(filepath.Join(g.Root, "7-herdr-pr", "repo"), "feature/7-herdr-pr")
}

// agePRCache makes the PR cache two hours old (the board's TTL is 5 minutes: the next lookup goes to gh).
func agePRCache(g *goldenWorld) {
	old := time.Now().Add(-2 * time.Hour)
	dir := filepath.Join(g.T, "cache", "task", "pr")
	ents, _ := os.ReadDir(dir)
	if len(ents) == 0 {
		g.t.Fatalf("no PR cache in %s", dir)
	}
	for _, e := range ents {
		must(g.t, os.Chtimes(filepath.Join(dir, e.Name()), old, old))
	}
}

func s(name string, args ...string) step { return step{name: name, args: args} }

func (st step) with(k, v string) step {
	m := map[string]string{k: v}
	for a, b := range st.env {
		m[a] = b
	}
	st.env = m
	return st
}

func (st step) up() step { st.herdrUp = true; return st }

func goldenSteps() []step {
	steps := []step{
		s("stage shown before any", "stage", "t1"),
		s("stage --json before any", "stage", "t1", "--json"),
		s("first stage", "stage", ".", "build"),
		s("briefing: build, the plan", "__briefing", "t1", "build"),
		s("accept add", "accept", "t1", "add", "the thing works", "--step", "run it", "--step", "see it"),
		s("accept add 2", "accept", ".", "add", "the docs say how"),
		s("accept list", "accept", "t1", "list"),
		s("accept list --json", "accept", "t1", "list", "--json"),
		s("ready build (plan)", "ready", ".", "build", "--note", "plan: x", "--check", "no: small"),
		s("ready build again (same proposal)", "ready", ".", "build", "--note", "plan: x", "--check", "no: small"),
		s("stage --json with a proposal", "stage", "t1", "--json"),
		s("stage --check at the plan gate", "stage", "t1", "--check", "yes: risky"),
		s("approve", "approve", "."),
		s("briefing: plan approved", "__briefing", "t1", "plan-approved"),
		s("stage --check no", "stage", "t1", "--check", "no"),
		s("map add-node", "map", "t1", "add-node", "api", "service", "The API", "--summary", "routes", "--link", "http://x"),
		s("map add-node 2", "map", "t1", "add-node", "db", "data", "DB", "--status", "doing"),
		s("map add-node bad kind", "map", "t1", "add-node", "x", "nope", "X"),
		s("map add-edge", "map", "t1", "add-edge", "api", "db"),
		s("map add-edge again", "map", "t1", "add-edge", "api", "db"),
		s("map add-edge cycle", "map", "t1", "add-edge", "db", "api"),
		s("map set", "map", "t1", "set", "db", "failed"),
		s("map order", "map", "t1", "order"),
		s("map order --json", "map", "t1", "order", "--json"),
		s("map show", "map", "t1", "show"),
		s("map mermaid", "map", "t1", "mermaid"),
		s("stage --check yes", "stage", "t1", "--check", "yes"),
		s("ready check (build done)", "ready", ".", "check", "--note", "built"),
		s("briefing: check", "__briefing", "t1", "check"),
		s("finding add blocking", "review-finding", "t1", "add", "blocking", "repo/x.go:12", "nil deref"),
		s("finding add minor", "review-finding", ".", "add", "minor", "y.go", "naming"),
		s("finding list", "review-finding", "t1", "list"),
		s("finding list --json", "review-finding", "t1", "list", "--json"),
		s("finding bad severity", "review-finding", "t1", "add", "major", "y.go", "x"),
		s("ready check: blocking → build", "ready", ".", "check", "--note", "review done"),
		s("briefing: back from check, with findings", "__briefing", "t1", "build"),
		s("finding set", "review-finding", "t1", "set", "f1", "fixed"),
		s("finding set missing", "review-finding", "t1", "set", "f9", "fixed"),
		s("ready check again", "ready", ".", "check"),
		s("ready check: review done", "ready", ".", "check", "--note", "all good", "--json"),
		s("briefing: test", "__briefing", "t1", "test"),
		s("briefing: test, the tester's own brief", "__briefing", "t1", "test").with("TASK_BRIEF_tester", "Also the db tool (read-only)."),
		s("accept pass", "accept", "t1", "pass", "a1", "--note", "ran it"),
		s("accept fail", "accept", "t1", "fail", "a2", "--note", "missing"),
		s("accept pass missing", "accept", "t1", "pass", "a9"),
		s("ready ship with a failure", "ready", ".", "ship", "--note", "evidence"),
		s("stage ship", "stage", "t1", "ship"),
		s("briefing: ship", "__briefing", "t1", "ship"),
		s("ship → build: a PR round", "ready", "t1", "build", "--note", "PR round: rename"),
		s("unusual step, no terminal", "stage", "t1", "done"),
		s("stage paused", "stage", "t1", "paused"),
		s("stage back to build", "stage", "t1", "build"),
		s("accept rm", "accept", "t1", "rm", "a2"),
		s("log", "log", "free text"),
		s("log with id", "log", "t1", "more text"),
	}
	for i := 1; i <= 5; i++ {
		steps = append(steps, s(fmt.Sprintf("log %d (rotation)", i), "log", "t1", fmt.Sprintf("entry %d", i)))
	}
	steps = append(steps,
		s("lint", "lint", "t1"),
		s("lint here", "lint"),
		s("stage check --yes outside build", "stage", "t1", "check", "--yes"),
		s("approve: not in build", "approve", "t1"),
		s("bad stage", "stage", "t1", "bogus"),
		s("ready without next", "ready", "t1"),
		s("unknown task", "stage", "nope"),
		s("compact-memory dry run", "compact-memory", "--dry-run", "t1"),
		s("compact-memory", "compact-memory", "t1"),
		// the reads (herdr down: the snapshot is empty)
		s("status", "status"),
		s("status --json", "status", "--json"),
		s("status --all --json", "status", "--all", "--json"),
		s("status of an epic that does not exist", "status", "nope"),
		s("status --pr --json (cache only)", "status", "--pr", "--json").with("TASK_PR_CACHE_ONLY", "1"),
		s("status --pr (cache only)", "status", "--pr").with("TASK_PR_CACHE_ONLY", "1"),
		s("list", "list"),
		s("list --json", "list", "--json"),
		s("list --all --json", "list", "--all", "--json"),
		s("stats --json", "stats", "--json"),
		s("stats", "stats"),
		s("map render, too small: the work order only", "map", "t1", "render", "--no-color", "--cols", "30", "--lines", "4"),
	)
	// herdr up and a GitHub task in an epic
	steps = append(steps, step{name: "fixture: the epic e1 and its task 7-herdr-pr", before: addPRTask})
	for _, a := range [][]string{{"status"}, {"status", "--json"}, {"status", "e1"}, {"status", "e1", "--json"},
		{"status", "--all", "--json"}, {"list"}, {"list", "--json"}, {"list", "--all", "--json"}} {
		steps = append(steps, s("herdr up: "+strings.Join(a, " "), a...).up())
	}
	steps = append(steps, s("herdr down: status of the epic --json", "status", "e1", "--json"))
	for _, m := range []string{"open", "approved", "failing", "none", "allow"} {
		steps = append(steps,
			step{name: "status --pr --json, gh " + m, args: []string{"status", "e1", "--pr", "--json"}, herdrUp: true, gh: m},
			step{name: "status --pr, gh " + m, args: []string{"status", "e1", "--pr"}, herdrUp: true, gh: m})
	}
	steps = append(steps,
		step{name: "status --pr --json, cached: first lookup", args: []string{"status", "e1", "--pr", "--json"}, gh: "open",
			env: map[string]string{"TASK_PR_CACHE_TTL": "300"}},
		step{name: "status --pr --json, gh down: the last good line, stale", args: []string{"status", "e1", "--pr", "--json"},
			gh: "down", before: agePRCache, env: map[string]string{"TASK_PR_CACHE_TTL": "300"}},
		s("status --pr, gh down: the last good line, stale", "status", "e1", "--pr").with("TASK_PR_CACHE_TTL", "300"),
		s("status --pr --json, cache only", "status", "e1", "--pr", "--json").with("TASK_PR_CACHE_ONLY", "1"),
	)
	for _, m := range []string{"line", "block", "brief"} {
		steps = append(steps, step{name: "summary --" + m, summary: m})
	}
	return steps
}

// TestGoldenBash runs the scenario through baton (or, with -bash, through the bash task to record it) and compares
// each step's exit code, stdout, stderr (as a set of lines) and t1's files with testdata/bash/<nn>.golden.
func TestGoldenBash(t *testing.T) {
	g := &goldenWorld{world: newWorld(t)}
	if *bashTask != "" {
		bt, err := filepath.Abs(*bashTask)
		must(t, err)
		*bashTask = bt
		g.dot = filepath.Dir(filepath.Dir(bt))
		g.write("config.sh", fmt.Sprintf("TASK_ROOT=%q\nTASK_REPOS_DIR=%q\nTASK_PROJECT_DIRS=()\n", g.Root, filepath.Join(g.T, "projects")))
	}
	g.copyFixture("t1", g.note())
	g.gitRepo(filepath.Join(g.note(), "repo"), "feature/t1")
	g.write("gh.mode", "")
	g.script("gh-fake", ghFake)
	g.script("herdr-up", herdrUp)
	// the bash's map render asks graph-easy for the chart; a chart wider than any pane gives the work order alone,
	// as baton's own drawing does in a 30-column pane
	g.script("graph-easy", "#!/bin/sh\nprintf '%0300d\\n' 0\n")
	g.env["TASK_GH"] = filepath.Join(g.Bin, "gh-fake")
	g.env["GH_MODE"] = filepath.Join(g.T, "gh.mode")

	dir := filepath.Join("testdata", "bash")
	if *bashTask != "" {
		must(t, os.RemoveAll(dir))
		must(t, os.MkdirAll(dir, 0o755))
	}
	failed := 0
	for i, st := range goldenSteps() {
		if st.before != nil {
			st.before(g)
		}
		if st.gh != "" {
			g.write("gh.mode", st.gh+"\n")
		}
		if st.args == nil && st.summary == "" {
			continue
		}
		got := g.runStep(st)
		file := filepath.Join(dir, fmt.Sprintf("%03d.golden", i+1))
		if *bashTask != "" {
			must(t, os.WriteFile(file, []byte(got), 0o644))
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v (record it with -bash <dotfiles>/bin/task)", file, err)
		}
		if plainErr(got) == plainErr(string(want)) {
			if why, ok := knownDiffs[st.name]; ok {
				t.Errorf("step %d %q now matches the bash: drop it from knownDiffs (%s)", i+1, st.name, why)
			}
			continue
		}
		// carry on from the bash's files, so one difference does not repeat in every later step
		g.restore(string(want))
		if why, ok := knownDiffs[st.name]; ok {
			t.Logf("step %d %q: known difference (%s)", i+1, st.name, why)
			continue
		}
		failed++
		t.Errorf("step %d %q differs from the bash (%s):\n%s", i+1, st.name, file, diffLines(plainErr(string(want)), plainErr(got)))
	}
}

// plainErr drops what the frozen goldens have and baton does not: the colors of stderr (baton prints none off a
// terminal).
func plainErr(s string) string {
	head, rest, ok := strings.Cut(s, "-- stderr (sorted)\n")
	if !ok {
		return s
	}
	errs, files, _ := strings.Cut(rest, "-- files of t1\n")
	return head + "-- stderr (sorted)\n" + sortedLines(sgr.ReplaceAllString(errs, "")) + "-- files of t1\n" + files
}

var sgr = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// runStep runs one step and renders what is compared: stdout without its trailing newlines (the bash's echo of a
// heredoc adds one; the parity scripts compared $(…) too, which drops them).
func (g *goldenWorld) runStep(st step) string {
	env := map[string]string{}
	for k, v := range st.env {
		env[k] = v
	}
	if st.herdrUp {
		env["HERDR_BIN_PATH"] = filepath.Join(g.Bin, "herdr-up")
	}
	var r result
	var shown string
	switch {
	case st.summary != "" && *bashTask != "":
		env["TASK_BATON"] = "0"
		r = g.exec(g.note(), env, "bash", filepath.Join(g.dot, "task", "cycle-summary.sh"), "--"+st.summary, g.note())
		shown = "summary --" + st.summary + " t1"
	case st.summary != "":
		r = g.baton(g.note(), env, "summary", "--"+st.summary, g.note())
		shown = "summary --" + st.summary + " t1"
	case *bashTask != "":
		env["TASK_BATON"] = "0"
		env["TASK_CONFIG"] = filepath.Join(g.T, "config.sh")
		env["TASK_DOTFILES"] = g.dot
		r = g.exec(g.note(), env, *bashTask, st.args...)
		shown = "task " + strings.Join(st.args, " ")
	default:
		r = g.baton(g.note(), env, st.args...)
		shown = "task " + strings.Join(st.args, " ")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n$ %s\n-- exit: %d\n-- stdout\n%s\n-- stderr (sorted)\n%s\n-- files of t1\n",
		st.name, shown, r.Code, strings.TrimRight(g.mask(r.Out), "\n"), sortedLines(g.mask(r.Err)))
	files := []string{"TASK.md", "LOG.md"}
	js, _ := filepath.Glob(filepath.Join(g.note(), ".task", "*.json"))
	sort.Strings(js)
	for _, j := range js {
		if filepath.Base(j) == "undo.json" { // baton's own, not in the bash: the clock is in it
			continue
		}
		files = append(files, filepath.Join(".task", filepath.Base(j)))
	}
	for _, f := range files {
		body, err := os.ReadFile(filepath.Join(g.note(), f))
		if err != nil {
			continue
		}
		fmt.Fprintf(&b, "== %s\n%s\n", f, g.mask(string(body)))
	}
	return b.String()
}

// knownDiffs are the steps where baton differs from the bash on purpose, and why. The bash is gone (Phase 5c), so
// the goldens are frozen: the test asks to drop an entry once its step matches again.
var knownDiffs = map[string]string{
	"stage paused":           "baton does not park blind: herdr cannot be read, so it says to park when the agents are idle",
	"briefing: check":        "it names the command finding (review-finding, its old name, still runs it)",
	"compact-memory dry run": "the hint names baton's command, doctor compact-memory (the old name still runs it)",
}

// unmask turns a golden's masked text back into files that later steps can read: the folder, and fixed values
// for the clock's.
func (g *goldenWorld) unmask(s string) string {
	s = strings.ReplaceAll(s, "ROOTDIR", g.T)
	s = strings.ReplaceAll(s, `"ts":TS`, fmt.Sprintf(`"ts": %d`, time.Now().Unix()))
	s = strings.ReplaceAll(s, `"idle_s": N`, `"idle_s": 0`)
	s = strings.ReplaceAll(s, "STAMP", "2026-12-12 10:00")
	return regexp.MustCompile(`\bAT\b`).ReplaceAllString(s, "2026-12-12T10:00:00+0000")
}

// restore writes t1's files as the golden has them (a file the golden lacks is removed).
func (g *goldenWorld) restore(golden string) {
	_, files, ok := strings.Cut(golden, "-- files of t1\n")
	if !ok {
		return
	}
	want := map[string]string{}
	// each file is "== name\n" + body + "\n": the split eats that last newline, except after the last file
	parts := strings.Split("\n"+files, "\n== ")[1:]
	for i, part := range parts {
		name, body, _ := strings.Cut(part, "\n")
		if i == len(parts)-1 {
			body = strings.TrimSuffix(body, "\n")
		}
		want[name] = body
	}
	for _, f := range []string{"TASK.md", "LOG.md", ".task/state.json", ".task/acceptance.json", ".task/review.json", ".task/map.json"} {
		p := filepath.Join(g.note(), f)
		if body, ok := want[f]; ok {
			must(g.t, os.WriteFile(p, []byte(g.unmask(body)), 0o644))
		} else {
			_ = os.Remove(p)
		}
	}
	for f, body := range want {
		must(g.t, os.WriteFile(filepath.Join(g.note(), f), []byte(g.unmask(body)), 0o644))
	}
}

// diffLines shows the first lines where want and got part, with a little context.
func diffLines(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	i := 0
	for i < len(w) && i < len(g) && w[i] == g[i] {
		i++
	}
	from := max(0, i-3)
	var b strings.Builder
	for j := from; j < i; j++ {
		b.WriteString("    " + w[j] + "\n")
	}
	for j := i; j < min(len(w), i+8); j++ {
		b.WriteString("  - " + w[j] + "\n")
	}
	for j := i; j < min(len(g), i+8); j++ {
		b.WriteString("  + " + g[j] + "\n")
	}
	return b.String()
}
