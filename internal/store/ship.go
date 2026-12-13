package store

import (
	"os"
	"path/filepath"
	"time"
)

// What `baton watch` checks of a task in ship before handing it to the bash's PR sync and nudge (cycle_tick,
// dotfiles task/cycle.sh): the PR cache's age, its lock, and whether a nudge could be due.

// PRSyncDue says whether the task's .task/pr.json is missing, empty or at least ttl old.
func PRSyncDue(dir string, ttl time.Duration, now time.Time) bool {
	fi, err := os.Stat(filepath.Join(dir, ".task", "pr.json"))
	return err != nil || fi.Size() == 0 || now.Sub(fi.ModTime()) >= ttl
}

// LockPRSync takes .task/pr.sync.lock (a folder, as the bash's mkdir lock). ok false when another sync holds it;
// a lock older than two minutes is dropped then (the next tick takes it). unlock removes it.
func LockPRSync(dir string, now time.Time) (unlock func(), ok bool) {
	lock := filepath.Join(dir, ".task", "pr.sync.lock")
	_ = os.MkdirAll(filepath.Dir(lock), 0o755)
	if err := os.Mkdir(lock, 0o755); err != nil {
		if fi, serr := os.Stat(lock); serr == nil && now.Sub(fi.ModTime()) > 2*time.Minute {
			_ = os.Remove(lock)
		}
		return nil, false
	}
	return func() { _ = os.Remove(lock) }, true
}

// NudgePending says whether a nudge could be due: the user posted on the PR (.task/pr-posted.json) and no nudge
// is drafted yet (.task/drafts/nudge.md). Ported from pr_nudge_check's first test (dotfiles task/cycle.sh).
func NudgePending(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, ".task", "pr-posted.json"))
	return err == nil && fi.Size() > 0 && !isFile(filepath.Join(dir, ".task", "drafts", "nudge.md"))
}
