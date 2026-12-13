package store

import (
	"os"
	"path/filepath"
	"strings"
)

// HeadSHA is the short (7) sha a worktree's HEAD points to, read from the git files (the store runs no process):
// .git is a folder or a "gitdir:" file, HEAD a sha or "ref: …", the ref a loose file or a line of packed-refs
// (in the common dir of a linked worktree). "" when it cannot tell.
func HeadSHA(worktree string) string {
	gitdir := filepath.Join(worktree, ".git")
	if fi, err := os.Stat(gitdir); err != nil {
		return ""
	} else if !fi.IsDir() {
		b, err := os.ReadFile(gitdir)
		if err != nil || !strings.HasPrefix(string(b), "gitdir:") {
			return ""
		}
		gitdir = strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
		if !filepath.IsAbs(gitdir) {
			gitdir = filepath.Join(worktree, gitdir)
		}
	}
	common := gitdir
	if b, err := os.ReadFile(filepath.Join(gitdir, "commondir")); err == nil {
		common = strings.TrimSpace(string(b))
		if !filepath.IsAbs(common) {
			common = filepath.Join(gitdir, common)
		}
	}
	head, err := os.ReadFile(filepath.Join(gitdir, "HEAD"))
	if err != nil {
		return ""
	}
	h := strings.TrimSpace(string(head))
	if ref, ok := strings.CutPrefix(h, "ref: "); ok {
		h = ""
		for _, d := range []string{gitdir, common} {
			if b, err := os.ReadFile(filepath.Join(d, ref)); err == nil {
				h = strings.TrimSpace(string(b))
				break
			}
		}
		if h == "" {
			b, _ := os.ReadFile(filepath.Join(common, "packed-refs"))
			for _, l := range strings.Split(string(b), "\n") {
				if f := strings.Fields(l); len(f) == 2 && f[1] == ref {
					h = f[0]
					break
				}
			}
		}
	}
	if len(h) < 7 {
		return ""
	}
	return h[:7]
}

// FindingSHA is the sha a review finding on loc records: the worktree its first path part names, else the task's
// first worktree. Ported from cmd_review_finding (dotfiles task/cycle.sh).
func FindingSHA(dir, loc string) string {
	if repo, _, ok := strings.Cut(loc, "/"); ok && exists(filepath.Join(dir, repo, ".git")) {
		return HeadSHA(filepath.Join(dir, repo))
	}
	subs, _ := filepath.Glob(filepath.Join(dir, "*"))
	for _, d := range subs {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && exists(filepath.Join(d, ".git")) {
			return HeadSHA(d)
		}
	}
	return ""
}
