// Package preflight runs the checks a task's environment must pass before the tester starts: the user's own, from
// config.toml's [[preflight]] (a VPN, a database tunnel: what only one place has never goes into the code), and the
// one every task needs, GitHub reachable from its first repository (when that repository has a GitHub remote). A
// failed check is a problem only the user can fix: the cycle shows it as "blocked: env" and the tester waits (ADR
// 0009).
// Ported from preflight (dotfiles task/cycle.sh).
package preflight

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/config"
)

// DefaultTimeout is a check's time when config.toml gives none.
const DefaultTimeout = 10 * time.Second

// Task is the task the checks run for: its code folder (where they run) and its space (which checks apply).
type Task struct {
	ID    string
	Dir   string
	Space string
}

// Runner runs the checks. Shell runs a command line in a folder with extra environment and a deadline (nil: sh -c);
// GitHub says whether GitHub answers from a repository folder (nil: gh repo view, through direnv when on).
type Runner struct {
	P      config.Preflight
	GH     string // the gh binary (TASK_GH)
	Direnv bool   // gh runs with the folder's account (TASK_DIRENV)
	Shell  func(ctx context.Context, dir string, env []string, command string) error
	GitHub func(ctx context.Context, repo string) error
}

// Problems is one line per failed check, in order (empty: all good). TASK_PREFLIGHT=off runs none; a faked problem
// (TASK_PREFLIGHT_FAIL, the tests) is the only one.
func (r Runner) Problems(ctx context.Context, t Task) []string {
	if r.P.Off {
		return nil
	}
	if r.P.Fail != "" {
		return []string{r.P.Fail}
	}
	var out []string
	env := []string{"TASK_ID=" + t.ID, "TASK_DIR=" + t.Dir, "TASK_SPACE=" + t.Space}
	for _, c := range r.P.Checks {
		if !applies(c, t.Space) {
			continue
		}
		d := DefaultTimeout
		if c.Timeout > 0 {
			d = time.Duration(c.Timeout) * time.Second
		}
		cctx, cancel := context.WithTimeout(ctx, d)
		err := r.shell()(cctx, t.Dir, env, c.Command)
		cancel()
		if err != nil {
			out = append(out, Message(c))
		}
	}
	if repo := FirstRepo(t.Dir); repo != "" {
		cctx, cancel := context.WithTimeout(ctx, 2*DefaultTimeout)
		err := r.github()(cctx, repo)
		cancel()
		if err != nil {
			out = append(out, "GitHub not reachable from "+filepath.Base(repo)+" (account or VPN)")
		}
	}
	return out
}

// Message is the line a failed check shows.
func Message(c config.Check) string {
	if c.Message != "" {
		return c.Message
	}
	return c.Name + " failed"
}

func applies(c config.Check, space string) bool {
	if len(c.Spaces) == 0 {
		return true
	}
	for _, s := range c.Spaces {
		if s == space {
			return true
		}
	}
	return false
}

// FirstRepo is the task's first repository folder (a subfolder with .git, by name), "" when it has none.
func FirstRepo(dir string) string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		p := filepath.Join(dir, e.Name())
		if fi, err := os.Stat(p); err != nil || !fi.IsDir() {
			continue
		}
		if _, err := os.Stat(filepath.Join(p, ".git")); err == nil {
			return p
		}
	}
	return ""
}

func (r Runner) shell() func(context.Context, string, []string, string) error {
	if r.Shell != nil {
		return r.Shell
	}
	return Shell
}

func (r Runner) github() func(context.Context, string) error {
	if r.GitHub != nil {
		return r.GitHub
	}
	return func(ctx context.Context, repo string) error { return GH(ctx, r.GH, r.Direnv, repo) }
}

// Shell runs command with sh -c in dir, its output dropped; past the deadline the shell is killed (a failure).
func Shell(ctx context.Context, dir string, env []string, command string) error {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	cmd.WaitDelay = time.Second // a child holding the pipes open does not outlive the deadline
	err := cmd.Run()
	if err == nil && ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

// GH asks GitHub for the repository of the folder (gh repo view), with the folder's account through direnv when on.
// A repository with no GitHub remote (a local one, or another host) has nothing to reach there: no problem (the bash
// asked gh anyway, and a local task's tester waited forever on "blocked: env").
// Ported from gh_in (dotfiles task/epic.sh).
func GH(ctx context.Context, bin string, direnv bool, repo string) error {
	if !OnGitHub(ctx, repo) {
		return nil
	}
	if bin == "" {
		bin = "gh"
	}
	args := []string{bin, "repo", "view", "--json", "name"}
	if direnv {
		if _, err := exec.LookPath("direnv"); err == nil {
			args = append([]string{"direnv", "exec", "."}, args...)
		}
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "DIRENV_LOG_FORMAT=")
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errors.New("timed out")
	}
	return nil
}

// OnGitHub says whether a remote of the repository is on GitHub (git remote -v names github.com, an SSH host alias
// such as github.com-work included). When git cannot tell, it says yes: the check runs as before.
func OnGitHub(ctx context.Context, repo string) bool {
	cmd := exec.CommandContext(ctx, "git", "-C", repo, "remote", "-v")
	out, err := cmd.Output()
	if err != nil {
		return true
	}
	return strings.Contains(string(out), "github.com")
}
