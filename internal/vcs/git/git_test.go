package git

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/vcs"
)

func gitRun(t *testing.T, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// clone is a main clone whose origin (a bare repository) has develop as its default branch and a branch "remote-only".
func clone(t *testing.T) (main, root string) {
	t.Helper()
	root, _ = filepath.EvalSymlinks(t.TempDir())
	seed, origin := filepath.Join(root, "seed"), filepath.Join(root, "origin.git")
	main = filepath.Join(root, "app")
	gitRun(t, "init", "-q", "-b", "develop", seed)
	gitRun(t, "-C", seed, "commit", "-q", "--allow-empty", "-m", "x")
	gitRun(t, "-C", seed, "branch", "remote-only")
	gitRun(t, "clone", "-q", "--bare", seed, origin)
	gitRun(t, "clone", "-q", origin, main)
	return main, root
}

func TestWorktreeLifeCycle(t *testing.T) {
	main, root := clone(t)
	g := Git{}
	if b := g.DefaultBase(main); b != "develop" {
		t.Errorf("DefaultBase = %q", b)
	}
	if err := g.Fetch(main, "remote-only"); err != nil || !g.HasRemote(main, "remote-only") || g.HasLocal(main, "remote-only") {
		t.Fatalf("fetch remote-only: %v", err)
	}
	if g.Fetch(main, "nope") == nil {
		t.Error("fetch of a missing branch succeeded")
	}
	wt := filepath.Join(root, "task", "app")
	if err := g.AddWorktree(main, wt, vcs.Add{Branch: "feature/1/x", Start: "origin/develop", New: true}); err != nil {
		t.Fatal(err)
	}
	wt2 := filepath.Join(root, "task", "app-r")
	if err := g.AddWorktree(main, wt2, vcs.Add{Branch: "remote-only", Start: "origin/remote-only", New: true, Track: true}); err != nil {
		t.Fatal(err)
	}
	if g.Branch(wt) != "feature/1/x" || g.MainOf(wt) != main || g.CheckedOut(main, "remote-only") != wt2 {
		t.Errorf("branch %q main %q checked out %q", g.Branch(wt), g.MainOf(wt), g.CheckedOut(main, "remote-only"))
	}
	if n, err := g.Dirty(wt); n != 0 || err != nil {
		t.Errorf("clean worktree: %d %v", n, err)
	}
	_ = os.WriteFile(filepath.Join(wt, "a"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(wt, "b"), []byte("x"), 0o644)
	if n, _ := g.Dirty(wt); n != 2 {
		t.Errorf("Dirty = %d, want 2", n)
	}
	if !g.Merged(wt, "") {
		t.Error("a branch at origin's default branch is merged")
	}
	for _, a := range [][]string{{"add", "a"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", wt}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", a, err, out)
		}
	}
	if g.Merged(wt, "") {
		t.Error("a commit of its own is not merged")
	}
	// a squashed pull request: the commits are in its head, not in the default branch; one made later is in neither
	head, _ := exec.Command("git", "-C", wt, "rev-parse", "HEAD").Output()
	first, _ := exec.Command("git", "-C", wt, "rev-parse", "HEAD~1").Output()
	if !g.Merged(wt, strings.TrimSpace(string(head))) {
		t.Error("in the merged pull request's head: merged")
	}
	if g.Merged(wt, strings.TrimSpace(string(first))) || g.Merged(wt, strings.Repeat("ab", 20)) {
		t.Error("a commit after the pull request's head (or an unknown head) is not merged")
	}
	if out, err := exec.Command("git", "-C", wt, "push", "-q", "origin", "HEAD:develop").CombinedOutput(); err != nil {
		t.Fatalf("push: %v %s", err, out)
	}
	if !g.Merged(wt, "") {
		t.Error("pushed to the default branch: merged")
	}
	if g.RemoveWorktree(main, wt) == nil {
		t.Error("removed a dirty worktree")
	}
	moved := filepath.Join(root, "moved")
	if err := g.MoveWorktree(main, wt2, moved); err != nil || g.MainOf(moved) == "" {
		t.Fatalf("MoveWorktree: %v", err)
	}
	if err := g.RemoveWorktree(main, moved); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(g.Remote(main), "origin.git") {
		t.Errorf("Remote = %q", g.Remote(main))
	}
	var b bytes.Buffer
	script := filepath.Join(root, "boot.sh")
	_ = os.WriteFile(script, []byte("echo booted $1\n"), 0o644)
	if err := g.Bootstrap(script, wt, &b); err != nil || b.String() != "  booted "+wt+"\n" {
		t.Errorf("Bootstrap: %v %q", err, b.String())
	}
	if err := g.Bootstrap(filepath.Join(root, "none.sh"), wt, &b); err != nil {
		t.Errorf("a missing script: %v", err)
	}
}

func TestBranchName(t *testing.T) {
	for _, c := range []struct{ p, t, s, v, want string }{
		{"feature", "123", "x", "", "feature/123/x"},
		{"feat", "", "x", "dev", "feat/x-dev"},
		{"feat", "7", "x", "pr3", "feat/7/x-pr3"},
	} {
		if got := vcs.BranchName(c.p, c.t, c.s, c.v); got != c.want {
			t.Errorf("BranchName(%q,%q,%q,%q) = %q", c.p, c.t, c.s, c.v, got)
		}
	}
}
