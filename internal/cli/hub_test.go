package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KeveenMenezes/baton/internal/tracker/prcache"
	"github.com/KeveenMenezes/baton/internal/tui"
	"github.com/KeveenMenezes/baton/internal/tui/hub"
)

// hub --lines / --preview / --help-keys: what the bash hub's fzf read (task/hub.sh), from Go.
func TestHub(t *testing.T) {
	proj := t.TempDir()
	_ = os.MkdirAll(filepath.Join(proj, "Zeta", ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(proj, "alpha", ".git"), 0o755)
	_ = os.MkdirAll(filepath.Join(proj, "plain"), 0o755)
	dir, run := fixture(t, map[string]string{"TASK_HUB_DIRS": proj, "TASK_PR_CACHE_ONLY": "1",
		"TASK_BRANCH_PREFIX": "feat", "FZF_PREVIEW_COLUMNS": "60"})
	saved := output
	t.Cleanup(func() { output = saved })
	output = func(_, name string, _ ...string) string {
		if name == "zoxide" {
			return filepath.Dir(dir) + "/t1\n/somewhere/else\n" + proj + "/alpha\n"
		}
		return ""
	}
	md, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
	_ = os.WriteFile(filepath.Join(dir, "TASK.md"), append([]byte("---\nstatus: active\n---\n"), md...), 0o644)
	ok := must(t)
	out := ok(run("hub", "--lines"))
	var keys []string
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(l, "\t")
		keys = append(keys, f[0]+":"+f[1])
	}
	want := "epic: task:t1 new:- dir:" + proj + "/alpha dir:" + proj + "/Zeta dir:/somewhere/else"
	if got := strings.Join(keys, " "); got != want {
		t.Errorf("hub --lines keys:\n%s\nwant\n%s", got, want)
	}
	if out := ok(run("hub", "--lines", "--mode", "column")); !strings.HasPrefix(out, "col\tplanned") || strings.Contains(out, "dir\t") {
		t.Errorf("column mode: %q", out)
	}
	pv := tui.Strip(ok(run("hub", "--preview", "task", "t1")))
	for _, s := range []string{"t1", "PRs", "worktrees"} {
		if !strings.Contains(pv, s) {
			t.Errorf("task preview lacks %q:\n%s", s, pv)
		}
	}
	if pv := ok(run("hub", "--preview", "new", "-")); !strings.Contains(pv, "branch feat/<ticket>/<slug>") {
		t.Errorf("new preview: %q", pv)
	}
	if pv := ok(run("hub", "--preview", "col", "review")); !strings.HasPrefix(pv, "Tasks in the review column") {
		t.Errorf("col preview: %q", pv)
	}
	if h := tui.Strip(ok(run("hub", "--help-keys"))); !strings.Contains(h, "start a role agent") {
		t.Errorf("help keys: %q", h)
	}
	for _, args := range [][]string{{"hub"}, {"pick"}, {"hub", "--pane", "nope"}, {"hub", "--bogus"}} {
		if code, _, _ := run(args...); code == 0 {
			t.Errorf("%v: no error (no terminal / bad args)", args)
		}
	}
}

// The popup's enter/R/C/n/N: the command it becomes gets the hub's terminal (stdin, stdout, stderr), so the
// wizards read their answers and open/agent are seen.
func TestHubBecome(t *testing.T) {
	root := t.TempDir()
	bin := filepath.Join(root, "task-bin")
	script := "#!/bin/sh\nread answer\necho \"ran: $* ($answer)\"\necho \"warn: $1\" >&2\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	_, run := fixture(t, map[string]string{"BATON_SELF": bin, "XDG_CACHE_HOME": root, "TASK_PR_CACHE_ONLY": "1",
		"TASK_HUB_DIRS": root, "TASK_AUTOPARK_EVERY": "86400"})
	host.Stdin = strings.NewReader("my-ticket\n")
	host.Screen = func(m tea.Model) (tea.Model, error) {
		m.(*hub.Model).Become = []string{"new-wizard"}
		return m, nil
	}
	code, out, errw := run("hub")
	if code != 0 || out != "ran: new-wizard (my-ticket)\n" || !strings.Contains(errw, "warn: new-wizard") {
		t.Errorf("become: %d %q %q", code, out, errw)
	}
}

// A load's PR cache is its own copy: ctrl-r's fresh read leaves the later reloads cached, and no load writes the
// env the others read from their goroutines.
func TestHubCache(t *testing.T) {
	base := prcache.Cache{TTL: -1}
	for _, c := range []struct {
		prs     hub.PRs
		ttl     int
		only    bool
		baseTTL int
	}{
		{hub.CacheOnly, -1, true, -1}, {hub.Cached, 300, false, -1}, {hub.Fresh, 0, false, -1}, {hub.Cached, 60, false, 60},
	} {
		b := base
		b.TTL = c.baseTTL
		got := hubCache(b, c.prs)
		if got.TTL != c.ttl || got.CacheOnly != c.only {
			t.Errorf("%v from ttl %d: ttl %d only %v", c.prs, c.baseTTL, got.TTL, got.CacheOnly)
		}
	}
	_, _ = fixture(t, map[string]string{"TASK_PR_CACHE_ONLY": "1", "TASK_HUB_DIRS": t.TempDir()})
	e, err := newEnv(io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	before := e.Tracker
	e.hubLoad("", false, false, hub.Fresh)
	e.hubLoad("", false, false, hub.Cached)
	if e.Tracker.PRCacheTTL != before.PRCacheTTL || e.Tracker.PRCacheOnly != before.PRCacheOnly {
		t.Errorf("hubLoad changed the env's tracker settings: %+v → %+v", before, e.Tracker)
	}
}
