// Package prcache keeps the PR line of each worktree in ${XDG_CACHE_HOME:-~/.cache}/task/pr/, one file per worktree,
// the same files the bash task reads and writes: the board and the hub reuse an answer for a while instead of
// calling gh on every refresh, and keep the last good one when gh fails.
// Ported from pr_line (dotfiles task/epic.sh).
package prcache

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// Cache reads PR lines through PRs.
type Cache struct {
	Dir       string // the cache folder (…/task/pr)
	TTL       int    // seconds an answer is reused (TASK_PR_CACHE_TTL); < 0: no cache, gh every time
	CacheOnly bool   // TASK_PR_CACHE_ONLY: the cache as it is, never a lookup (the hub's preview)
	PRs       tracker.PRs
	Now       func() time.Time
}

// Dir is the cache folder for an XDG_CACHE_HOME and a HOME.
func Dir(xdgCache, home string) string {
	if xdgCache == "" {
		xdgCache = filepath.Join(home, ".cache")
	}
	return filepath.Join(xdgCache, "task", "pr")
}

// Key is a worktree's file name: / and spaces become _ (the bash tr '/ ' '__').
func Key(wt string) string { return strings.NewReplacer("/", "_", " ", "_").Replace(wt) }

var (
	failedRx = regexp.MustCompile(`: gh (failed|blocked)`)
	staleRx  = regexp.MustCompile(` · stale .*`)
)

// Dur is seconds as 3d / 5h / 12m.
// Ported from dur (dotfiles task/layout.sh).
func Dur(s int64) string {
	switch {
	case s >= 172800:
		return fmt.Sprintf("%dd", s/86400)
	case s >= 3600:
		return fmt.Sprintf("%dh", s/3600)
	default:
		return fmt.Sprintf("%dm", s/60)
	}
}

func lineOf(s string) string {
	if s == "" {
		return ""
	}
	return s + "\n"
}

// Line is what pr_line prints for a worktree: "" when the branch has no PR, else one line ending in \n.
func (c Cache) Line(ctx context.Context, wt string) string {
	f := filepath.Join(c.Dir, Key(wt))
	if c.CacheOnly {
		if b, err := os.ReadFile(f); err == nil {
			return string(b)
		}
		return fmt.Sprintf("%s: ? (no PR data cached yet)\n", filepath.Base(wt))
	}
	if c.TTL < 0 {
		return lineOf(c.PRs.PRLine(ctx, wt))
	}
	now := c.Now().Unix()
	old, err := os.ReadFile(f)
	fi, serr := os.Stat(f)
	if err == nil && serr == nil && now-fi.ModTime().Unix() < int64(c.TTL) {
		return string(old)
	}
	nw := lineOf(c.PRs.PRLine(ctx, wt))
	// gh failed (no VPN…): keep the last good answer, marked stale with its age, rather than guess
	if failedRx.MatchString(nw) && len(old) > 0 && !failedRx.Match(old) && serr == nil {
		prev := strings.TrimRight(staleRx.ReplaceAllString(string(old), ""), "\n")
		return fmt.Sprintf("%s · stale %s\n", prev, Dur(now-fi.ModTime().Unix()))
	}
	c.save(f, nw)
	return nw
}

// save writes the answer through a temp file of its own (the bash's $f.tmp, safe under concurrent lookups).
func (c Cache) save(f, line string) {
	if os.MkdirAll(c.Dir, 0o755) != nil {
		return
	}
	t, err := os.CreateTemp(c.Dir, filepath.Base(f)+".tmp*")
	if err != nil {
		return
	}
	_, werr := t.WriteString(line)
	if cerr := t.Close(); werr != nil || cerr != nil || os.Chmod(t.Name(), 0o644) != nil || os.Rename(t.Name(), f) != nil {
		_ = os.Remove(t.Name())
	}
}
