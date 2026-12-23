// Package git is the vcs adapter that runs the git CLI.
package git

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/KeveenMenezes/baton/internal/vcs"
)

// Git runs Bin (default git).
type Git struct{ Bin string }

var _ vcs.VCS = Git{}

func (g Git) bin() string {
	if g.Bin == "" {
		return "git"
	}
	return g.Bin
}

func (g Git) run(dir string, args ...string) (string, error) {
	var out, errb bytes.Buffer
	c := exec.Command(g.bin(), append([]string{"-C", dir}, args...)...)
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimRight(out.String(), "\n"), nil
}

// DefaultBase implements vcs.VCS. Ported from git_default_base (dotfiles task/lib.sh).
func (g Git) DefaultBase(main string) string {
	if b, err := g.run(main, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && b != "" {
		return strings.TrimPrefix(b, "origin/")
	}
	for _, b := range []string{"develop", "main", "master"} {
		if g.HasRemote(main, b) {
			return b
		}
	}
	return "main"
}

// MainOf implements vcs.VCS. Ported from git_main_of (dotfiles task/lib.sh).
func (g Git) MainOf(dir string) string {
	out, err := g.run(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			return p
		}
	}
	return ""
}

// Branch implements vcs.VCS.
func (g Git) Branch(dir string) string {
	b, _ := g.run(dir, "branch", "--show-current")
	return b
}

// Dirty implements vcs.VCS.
func (g Git) Dirty(dir string) (int, error) {
	out, err := g.run(dir, "status", "--porcelain")
	if err != nil {
		return 0, err
	}
	if out == "" {
		return 0, nil
	}
	return len(strings.Split(out, "\n")), nil
}

// Merged implements vcs.VCS. What origin's branch had at the last fetch is enough for a yes; a no is asked again
// after a fetch (offline, it stays a no).
func (g Git) Merged(dir, head string) bool {
	main := g.MainOf(dir)
	if main == "" {
		return false
	}
	base := g.DefaultBase(main)
	in := func(commit string) bool {
		_, err := g.run(dir, "merge-base", "--is-ancestor", "HEAD", commit)
		return err == nil
	}
	remote := "refs/remotes/origin/" + base
	if in(remote) || head != "" && in(head) {
		return true
	}
	return g.Fetch(main, base) == nil && in(remote) || head != "" && g.Fetch(main, head) == nil && in(head)
}

// CheckedOut implements vcs.VCS.
func (g Git) CheckedOut(main, branch string) string {
	out, err := g.run(main, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	w := ""
	for _, l := range strings.Split(out, "\n") {
		if p, ok := strings.CutPrefix(l, "worktree "); ok {
			w = p
		}
		if l == "branch refs/heads/"+branch {
			return w
		}
	}
	return ""
}

// Fetch implements vcs.VCS.
func (g Git) Fetch(main, ref string) error {
	_, err := g.run(main, "fetch", "-q", "origin", ref)
	return err
}

// HasLocal implements vcs.VCS.
func (g Git) HasLocal(main, branch string) bool {
	_, err := g.run(main, "show-ref", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// HasRemote implements vcs.VCS.
func (g Git) HasRemote(main, branch string) bool {
	_, err := g.run(main, "show-ref", "--verify", "--quiet", "refs/remotes/origin/"+branch)
	return err == nil
}

// AddWorktree implements vcs.VCS. Ported from add_worktree (dotfiles bin/task).
func (g Git) AddWorktree(main, path string, a vcs.Add) error {
	args := []string{"worktree", "add", "-q"}
	switch {
	case !a.New:
		args = append(args, path, a.Branch)
	case a.Track:
		args = append(args, "--track", "-b", a.Branch, path, a.Start)
	default:
		args = append(args, "--no-track", "-b", a.Branch, path, a.Start)
	}
	_, err := g.run(main, args...)
	return err
}

// RemoveWorktree implements vcs.VCS.
func (g Git) RemoveWorktree(main, path string) error {
	_, err := g.run(main, "worktree", "remove", path)
	return err
}

// MoveWorktree implements vcs.VCS. Ported from cmd_relink (dotfiles task/relink.sh).
func (g Git) MoveWorktree(main, from, to string) error {
	_, err := g.run(main, "worktree", "move", from, to)
	return err
}

// Remote implements vcs.VCS.
func (g Git) Remote(dir string) string {
	u, _ := g.run(dir, "remote", "get-url", "origin")
	return strings.SplitN(u, "\n", 2)[0]
}

// Bootstrap implements vcs.VCS: bash script worktree, its output indented by two spaces (the bash `sed 's/^/  /'`);
// a missing script is skipped.
func (g Git) Bootstrap(script, worktree string, w io.Writer) error {
	if script == "" {
		return nil
	}
	if _, err := os.Stat(script); err != nil {
		return nil
	}
	out, err := exec.Command("bash", script, worktree).CombinedOutput()
	for _, l := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if l != "" {
			fmt.Fprintf(w, "  %s\n", l)
		}
	}
	return err
}
