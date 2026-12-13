package github

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// repo is a git repository on branch feat/5/x with an origin on github.com/me/tool.
func repo(t *testing.T) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), "tool")
	for _, a := range [][]string{
		{"init", "-q", "-b", "feat/5/x", d},
		{"-C", d, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "x"},
		{"-C", d, "remote", "add", "origin", "git@github.com:me/tool.git"},
	} {
		if out, err := exec.Command("git", a...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	return d
}

func fake(t *testing.T, env ...string) (*GitHub, string) {
	t.Helper()
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("the fake gh needs jq")
	}
	bin, _ := filepath.Abs("testdata/gh")
	log := filepath.Join(t.TempDir(), "gh.log")
	base := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "FAKE_GH_LOG=" + log}
	return &GitHub{Bin: bin, Env: append(base, env...)}, log
}

func read(t *testing.T, f string) string {
	t.Helper()
	b, _ := os.ReadFile(f)
	return string(b)
}

// The cases of pr_line_gh's jq (dotfiles task/epic.sh).
func TestPRLineJQ(t *testing.T) {
	for _, c := range []struct{ name, j, want string }{
		{"approved, checks ok", `{"number":7,"state":"OPEN","isDraft":false,"reviewDecision":"APPROVED","statusCheckRollup":[{"conclusion":"SUCCESS"}]}`, "r #7 open ✓ checks approved"},
		{"no checks, awaiting", `{"number":1,"state":"OPEN","isDraft":false,"reviewDecision":"REVIEW_REQUIRED","statusCheckRollup":[]}`, "r #1 open awaiting review"},
		{"draft, pending", `{"number":2,"state":"OPEN","isDraft":true,"reviewDecision":null,"statusCheckRollup":[{"conclusion":"","status":"QUEUED"},{"state":"SUCCESS"}]}`, "r #2 open draft … checks"},
		{"null conclusion falls to state", `{"number":2,"state":"OPEN","isDraft":true,"statusCheckRollup":[{"conclusion":null,"state":"pending"}]}`, "r #2 open draft … checks"},
		{"failures win", `{"number":3,"state":"OPEN","isDraft":false,"reviewDecision":"CHANGES_REQUESTED","statusCheckRollup":[{"conclusion":"failure"},{"conclusion":"TIMED_OUT"},{"conclusion":""}]}`, "r #3 open ✗2 checks changes requested"},
		{"merged", `{"number":4,"state":"MERGED","isDraft":false,"reviewDecision":"","statusCheckRollup":[{"conclusion":"SUCCESS"},{"conclusion":"NEUTRAL"}]}`, "r #4 merged ✓ checks"},
		{"closed draft", `{"number":5,"state":"CLOSED","isDraft":true}`, "r #5 closed draft"},
		{"not JSON", `{`, ""},
	} {
		if got := prLine("r", []byte(c.j)); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPRLine(t *testing.T) {
	d := repo(t)
	for mode, want := range map[string]string{
		"":        "tool #7 open ✓ checks approved",
		"noise":   "tool #3 open draft … checks",
		"nopr":    "",
		"ipblock": "tool: gh blocked by the acme IP allow list (VPN off?)",
		"failed":  "tool: gh failed: HTTP 502: Bad gateway (https://api.github.com/graphql) and a long tail that goes on past the cut of one hundre",
	} {
		g, log := fake(t, "FAKE_GH_MODE="+mode)
		if got := g.PRLine(context.Background(), d); got != want {
			t.Errorf("mode %q: got %q, want %q", mode, got, want)
		}
		if l := read(t, log); !strings.HasPrefix(l, "pr view feat/5/x --json number,state,isDraft,reviewDecision,statusCheckRollup|") {
			t.Errorf("mode %q: gh called with %q", mode, l)
		}
	}
	g, log := fake(t)
	if got := g.PRLine(context.Background(), t.TempDir()); got != "" || read(t, log) != "" {
		t.Errorf("not a repository: %q, gh %q", got, read(t, log))
	}
}

func TestRepoOf(t *testing.T) {
	if got := RepoOf(context.Background(), repo(t)); got != "me/tool" {
		t.Errorf("got %q", got)
	}
	if got := RepoOf(context.Background(), t.TempDir()); got != "" {
		t.Errorf("no repo: %q", got)
	}
	for u, want := range map[string]string{
		"https://github.com/o/r.git": "o/r", "ssh://git@github.com/o/r": "o/r", "git@github.com:o/r.git": "o/r",
		"https://gitlab.com/o/r": "", "https://github.com/o/r/x": "",
	} {
		got := ""
		if m := remote.FindStringSubmatch(u); m != nil {
			got = strings.TrimSuffix(m[2], ".git")
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", u, got, want)
		}
	}
}

// Ported from the e2e checks of tracker_github (dotfiles task/tests/e2e.sh).
func TestStart(t *testing.T) {
	d := repo(t)
	ctx := context.Background()

	g, log := fake(t)
	st, err := g.Start(ctx, "me/tool#5", []string{t.TempDir(), d})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(st.Done, ", ") != "assigned to me, branch feat/5/x linked" || st.Assignees == nil || *st.Assignees != "me" {
		t.Errorf("started %+v", st)
	}
	l := strings.ReplaceAll(read(t, log), "\n", " ")
	for _, want := range []string{"-F o=me -F r=tool -F n=5", "addAssigneesToAssignable", "-f i=I_1 -f u[]=U_me", "createLinkedBranch", "-f i=I_1 -f r=R_1 -f o=", "-f b=feat/5/x"} {
		if !strings.Contains(l, want) {
			t.Errorf("gh log lacks %q: %s", want, l)
		}
	}

	g, log = fake(t, "FAKE_GH_ASSIGNEES=bob,me", "FAKE_GH_LINKED=feat/5/x")
	st, err = g.Start(ctx, "me/tool#5", []string{d})
	if err != nil || len(st.Done) != 0 || *st.Assignees != "bob,me" || strings.Contains(read(t, log), "mutation") {
		t.Errorf("already done: %+v %v %s", st, err, read(t, log))
	}

	g, _ = fake(t, "FAKE_GH_ASSIGNEES=bob", "FAKE_GH_MODE=mutfail")
	st, _ = g.Start(ctx, "me/tool#5", []string{d})
	if strings.Join(st.Done, ", ") != "could not assign it, could not link branch feat/5/x" || *st.Assignees != "bob" {
		t.Errorf("mutations fail: %+v", st)
	}

	g, log = fake(t)
	st, _ = g.Start(ctx, "me/other#5", []string{d}) // no worktree on that repository: no branch to link
	if strings.Join(st.Done, ", ") != "assigned to me" || strings.Contains(read(t, log), "createLinkedBranch") {
		t.Errorf("other repo: %+v", st)
	}

	g, _ = fake(t, "FAKE_GH_MODE=readfail")
	if _, err := g.Start(ctx, "me/tool#5", nil); err == nil || err.Error() != "could not read me/tool#5" {
		t.Errorf("read fails: %v", err)
	}
	g, _ = fake(t, "FAKE_GH_MODE=noissue")
	if _, err := g.Start(ctx, "me/tool#5", nil); err == nil || err.Error() != "issue not found: me/tool#5" {
		t.Errorf("no issue: %v", err)
	}
}

// Without TASK_WORK_GH_ORGS the logged-in accounts are probed (gh_use_account_for); a GH_TOKEN already set wins.
func TestToken(t *testing.T) {
	ctx := context.Background()
	g, _ := fake(t, "FAKE_GH_SEES=1")
	if tok := g.token(ctx, "me/tool"); tok != "" {
		t.Errorf("active account sees it: %q", tok)
	}
	g, _ = fake(t)
	if tok := g.token(ctx, "me/tool"); tok != "tok-other" {
		t.Errorf("another account: %q", tok)
	}
	g, _ = fake(t, "GH_TOKEN=mine")
	if tok := g.token(ctx, "me/tool"); tok != "mine" {
		t.Errorf("GH_TOKEN set: %q", tok)
	}
	g, log := fake(t)
	g.WorkOrgs = []string{"acme"} // work orgs without direnv: gh keeps its own account
	if tok := g.token(ctx, "acme/x"); tok != "" || read(t, log) != "" {
		t.Errorf("work orgs, no direnv: %q %s", tok, read(t, log))
	}
}

func TestItem(t *testing.T) {
	g, _ := fake(t, "GH_TOKEN=x")
	it, err := g.Item(context.Background(), "me/tool#5")
	if err != nil || it.Title != "Fix it" || it.State != "open" || it.URL != "https://github.com/me/tool/issues/5" || it.Ref != "me/tool#5" {
		t.Errorf("%+v %v", it, err)
	}
	if _, err := g.Item(context.Background(), "tool#5"); err == nil {
		t.Error("bad ref accepted")
	}
}
