package preflight

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/config"
)

func repoDir(t *testing.T, repos ...string) string {
	t.Helper()
	d := t.TempDir()
	for _, r := range repos {
		if err := os.MkdirAll(filepath.Join(d, r, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestProblems(t *testing.T) {
	checks := []config.Check{
		{Name: "VPN", Command: "vpn", Message: "VPN off", Spaces: []string{"work"}},
		{Name: "tunnel", Command: "tunnel"},
		{Name: "ok", Command: "ok"},
	}
	fail := map[string]bool{"vpn": true, "tunnel": true}
	var envs []string
	shell := func(_ context.Context, _ string, env []string, c string) error {
		envs = env
		if fail[c] {
			return errors.New("exit 1")
		}
		return nil
	}
	ghDown := func(context.Context, string) error { return errors.New("401") }
	ghUp := func(context.Context, string) error { return nil }
	dir := repoDir(t, "b-repo", "a-repo")
	cases := []struct {
		name  string
		p     config.Preflight
		space string
		gh    func(context.Context, string) error
		want  []string
	}{
		{"work, all fail", config.Preflight{Checks: checks}, "work", ghDown,
			[]string{"VPN off", "tunnel failed", "GitHub not reachable from a-repo (account or VPN)"}},
		{"personal skips the work check", config.Preflight{Checks: checks}, "personal", ghUp, []string{"tunnel failed"}},
		{"off", config.Preflight{Checks: checks, Off: true}, "work", ghDown, nil},
		{"faked", config.Preflight{Checks: checks, Fail: "VPN off (fake)"}, "work", ghDown, []string{"VPN off (fake)"}},
		{"no checks, GitHub up", config.Preflight{}, "work", ghUp, nil},
	}
	for _, c := range cases {
		r := Runner{P: c.p, Shell: shell, GitHub: c.gh}
		got := r.Problems(context.Background(), Task{ID: "t1", Dir: dir, Space: c.space})
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if strings.Join(envs, " ") != "TASK_ID=t1 TASK_DIR="+dir+" TASK_SPACE=personal" { // the last run that called a check
		t.Errorf("env: %v", envs)
	}
}

func TestNoRepoNoGitHub(t *testing.T) {
	called := false
	r := Runner{GitHub: func(context.Context, string) error { called = true; return errors.New("x") }}
	if got := r.Problems(context.Background(), Task{Dir: t.TempDir()}); got != nil || called {
		t.Errorf("%q %v", got, called)
	}
}

func TestShell(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if err := Shell(ctx, dir, []string{"X=1"}, `test "$X" = 1 && test "$(pwd -P)" = "$(cd "`+dir+`" && pwd -P)"`); err != nil {
		t.Errorf("ok command: %v", err)
	}
	if err := Shell(ctx, dir, nil, "exit 3"); err == nil {
		t.Error("exit 3 passed")
	}
	cctx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := Shell(cctx, dir, nil, "sleep 5"); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("timeout: %v after %v", err, time.Since(start))
	}
}

func TestTimeoutFromConfig(t *testing.T) {
	var got time.Duration
	shell := func(ctx context.Context, _ string, _ []string, _ string) error {
		dl, _ := ctx.Deadline()
		got = time.Until(dl).Round(time.Second)
		return nil
	}
	r := Runner{P: config.Preflight{Checks: []config.Check{{Name: "x", Command: "x", Timeout: 3}}}, Shell: shell}
	r.Problems(context.Background(), Task{Dir: t.TempDir()})
	if got != 3*time.Second {
		t.Errorf("deadline %v", got)
	}
}

// A local repository (no remote) or one on another host has nothing to ask GitHub; one with a GitHub remote does,
// an SSH host alias included. Found by the clean Linux account (test/linux-clean): its local task's tester waited on
// "GitHub not reachable".
func TestOnGitHub(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	repo := func(remote string) string {
		d := t.TempDir()
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", remote}} {
			if remote == "" && args[0] == "remote" {
				continue
			}
			if out, err := exec.Command("git", append([]string{"-C", d}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v %s", args, err, out)
			}
		}
		return d
	}
	ctx := context.Background()
	for remote, want := range map[string]bool{
		"":                                  false,
		"https://gitlab.com/me/x.git":       false,
		"https://github.com/me/x.git":       true,
		"git@github.com-work:company/x.git": true,
	} {
		if got := OnGitHub(ctx, repo(remote)); got != want {
			t.Errorf("remote %q: %v, want %v", remote, got, want)
		}
	}
	if !OnGitHub(ctx, t.TempDir()) { // not a repository: git cannot tell, the check runs
		t.Error("not a repository: want the check to run")
	}
	if err := GH(ctx, "/nonexistent/gh", false, repo("")); err != nil { // never asks gh
		t.Errorf("a local repository asked GitHub: %v", err)
	}
}
