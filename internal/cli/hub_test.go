package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/tui"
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
