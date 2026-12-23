package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Ported from pr_new_comments, pr_drafts and the PR lines of cycle_frame (dotfiles task/cycle.sh).
func TestPRRoundAndDrafts(t *testing.T) {
	dir := t.TempDir()
	if r := PRRound(dir, model.State{}); r.Present {
		t.Errorf("no pr.json: %+v", r)
	}
	if l, n, nudge := Drafts(dir); l != nil || n != 0 || nudge {
		t.Errorf("no drafts: %v %d %v", l, n, nudge)
	}
	td := filepath.Join(dir, ".task", "drafts")
	_ = os.MkdirAll(td, 0o755)
	pr := `{"prs": [{"repo": "o/a", "number": 1, "me": "me", "merged": false, "comments": [
	  {"id": "i1", "author": "ana"}, {"id": "i2", "author": "me"}, {"id": "r3", "author": "bia"}]},
	 {"repo": "o/b", "number": 2, "me": "me", "merged": true, "comments": [{"id": 7, "author": "caio"}]}], "stale": true}`
	_ = os.WriteFile(filepath.Join(dir, ".task", "pr.json"), []byte(pr), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".task", "pr-seen.json"), []byte(`["r3", 7]`), 0o644)
	r := PRRound(dir, model.State{})
	if !r.Present || r.NewComments != 1 || r.Merged || !r.Stale || r.At.IsZero() {
		t.Errorf("round %+v", r)
	}
	long := strings.Repeat("é", 70) // 140 bytes: cut at 120 on a rune
	_ = os.WriteFile(filepath.Join(td, "reply-i1.md"), []byte("thanks,\nfixed"), 0o644)
	_ = os.WriteFile(filepath.Join(td, "reply-r9.md"), []byte(long), 0o644)
	_ = os.WriteFile(filepath.Join(td, "nudge.md"), []byte("ping"), 0o644)
	l, n, nudge := Drafts(dir)
	want := []string{"reply i1: thanks, fixed", "reply r9: " + strings.Repeat("é", 60), "nudge (copied, not posted): ping"}
	if strings.Join(l, "|") != strings.Join(want, "|") || n != 2 || !nudge {
		t.Errorf("drafts %q %d %v", l, n, nudge)
	}
}
