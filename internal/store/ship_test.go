package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestShipChecks(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	if !PRSyncDue(dir, 5*time.Minute, now) {
		t.Error("no pr.json: due")
	}
	_ = os.MkdirAll(filepath.Join(dir, ".task", "drafts"), 0o755)
	pr := filepath.Join(dir, ".task", "pr.json")
	_ = os.WriteFile(pr, []byte("{}"), 0o644)
	if PRSyncDue(dir, 5*time.Minute, now) {
		t.Error("fresh pr.json: not due")
	}
	_ = os.Chtimes(pr, now.Add(-6*time.Minute), now.Add(-6*time.Minute))
	if !PRSyncDue(dir, 5*time.Minute, now) {
		t.Error("old pr.json: due")
	}
	unlock, ok := LockPRSync(dir, now)
	if !ok {
		t.Fatal("lock")
	}
	if _, ok := LockPRSync(dir, now); ok {
		t.Error("held lock taken twice")
	}
	if _, ok := LockPRSync(dir, now.Add(3*time.Minute)); ok || isDir(filepath.Join(dir, ".task", "pr.sync.lock")) {
		t.Error("a stale lock is dropped, not taken")
	}
	unlock()
	if NudgePending(dir) {
		t.Error("nothing posted")
	}
	_ = os.WriteFile(filepath.Join(dir, ".task", "pr-posted.json"), []byte(`{"at":1}`), 0o644)
	if !NudgePending(dir) {
		t.Error("posted, no draft")
	}
	_ = os.WriteFile(filepath.Join(dir, ".task", "drafts", "nudge.md"), []byte("hi"), 0o644)
	if NudgePending(dir) {
		t.Error("drafted")
	}
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }
