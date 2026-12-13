package prcache

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/tracker/fake"
)

// Ported from pr_line's cache cases (dotfiles task/epic.sh, task/tests/e2e.sh).
func TestLine(t *testing.T) {
	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0)
	wt := "/t/task-a/repo a"
	f := &fake.Tracker{Lines: map[string]string{wt: "repo a #7 open ✓ checks"}}
	c := Cache{Dir: filepath.Join(t.TempDir(), "task", "pr"), TTL: 60, PRs: f, Now: func() time.Time { return now }}
	file := filepath.Join(c.Dir, "_t_task-a_repo_a")

	if got := c.Line(ctx, wt); got != "repo a #7 open ✓ checks\n" {
		t.Fatalf("first: %q", got)
	}
	if b, _ := os.ReadFile(file); string(b) != "repo a #7 open ✓ checks\n" {
		t.Fatalf("cache file: %q", b)
	}
	_ = os.Chtimes(file, now.Add(-30*time.Second), now.Add(-30*time.Second))
	f.Lines[wt] = "repo a #7 merged"
	if got := c.Line(ctx, wt); got != "repo a #7 open ✓ checks\n" {
		t.Errorf("fresh cache: %q", got)
	}

	// gh fails after the TTL: the old answer, marked stale with its age
	_ = os.Chtimes(file, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	f.Lines[wt] = "repo a: gh blocked by the acme IP allow list (VPN off?)"
	if got := c.Line(ctx, wt); got != "repo a #7 open ✓ checks · stale 2h\n" {
		t.Errorf("stale: %q", got)
	}
	if b, _ := os.ReadFile(file); string(b) != "repo a #7 open ✓ checks\n" {
		t.Errorf("the good answer was overwritten: %q", b)
	}

	// back online: the new answer replaces it; no PR: empty
	f.Lines[wt] = ""
	if got := c.Line(ctx, wt); got != "" {
		t.Errorf("no PR: %q", got)
	}
	// a failure over no good answer is kept as it is
	_ = os.Chtimes(file, now.Add(-2*time.Hour), now.Add(-2*time.Hour))
	f.Lines[wt] = "repo a: gh failed: HTTP 502"
	if got := c.Line(ctx, wt); got != "repo a: gh failed: HTTP 502\n" {
		t.Errorf("failure without a good answer: %q", got)
	}
	if m, _ := filepath.Glob(filepath.Join(c.Dir, "*.tmp*")); len(m) > 0 {
		t.Errorf("temp files left: %v", m)
	}

	only := Cache{Dir: c.Dir, CacheOnly: true, PRs: f}
	if got := only.Line(ctx, wt); got != "repo a: gh failed: HTTP 502\n" {
		t.Errorf("cache only: %q", got)
	}
	if got := only.Line(ctx, "/t/b/other"); got != "other: ? (no PR data cached yet)\n" {
		t.Errorf("cache only, nothing cached: %q", got)
	}

	f.Lines[wt] = "repo a #8 open"
	none := Cache{Dir: c.Dir, TTL: -1, PRs: f}
	if got := none.Line(ctx, wt); got != "repo a #8 open\n" {
		t.Errorf("no cache: %q", got)
	}
}

func TestDurAndDir(t *testing.T) {
	for s, want := range map[int64]string{59: "0m", 600: "10m", 3600: "1h", 172799: "47h", 172800: "2d"} {
		if got := Dur(s); got != want {
			t.Errorf("Dur(%d) = %q, want %q", s, got, want)
		}
	}
	if Dir("/x", "/h") != "/x/task/pr" || Dir("", "/h") != "/h/.cache/task/pr" {
		t.Errorf("Dir: %s %s", Dir("/x", "/h"), Dir("", "/h"))
	}
}
