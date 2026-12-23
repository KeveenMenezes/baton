package github

import (
	"context"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/model"
)

// The PR round's reads and writes, ported from pr_sync / pr_drafts / cmd_pr_body (dotfiles task/cycle.sh): empty
// review bodies dropped, ids prefixed r/c/i, the inline line falling back to original_line, direnv noise skipped.
func TestReviews(t *testing.T) {
	ctx := context.Background()
	wt := repo(t)
	g, log := fake(t)
	pr, found, err := g.Review(ctx, wt)
	if err != nil || !found {
		t.Fatalf("Review: %v %v", found, err)
	}
	ids := []string{}
	for _, c := range pr.Comments {
		ids = append(ids, c.ID+":"+c.Kind+":"+c.Author)
	}
	if pr.Number != 7 || pr.Me != "me" || pr.Merged || pr.Head != "abc123" || pr.URL == "" ||
		strings.Join(ids, " ") != "rPRR_1:review:ana cIC_3:comment:me i55:inline:bob" || pr.Comments[2].Line != 12 {
		t.Errorf("Review = %+v", pr)
	}
	if err := g.Reply(ctx, wt, 7, pr.Comments[2], "because"); err != nil {
		t.Error(err)
	}
	if err := g.Reply(ctx, wt, 7, model.Comment{ID: "rPRR_1", Kind: "review"}, "fixed"); err != nil {
		t.Error(err)
	}
	if err := g.RequestReview(ctx, wt, 7, "ana"); err != nil {
		t.Error(err)
	}
	if n, err := g.EditBody(ctx, wt, "## x"); n != 7 || err != nil {
		t.Errorf("EditBody = %d %v", n, err)
	}
	l := read(t, log)
	for _, want := range []string{"pulls/7/comments/55/replies -f body=because", "pr comment 7 --body fixed", "pr edit 7 --body ## x"} {
		if !strings.Contains(l, want) {
			t.Errorf("gh log misses %q:\n%s", want, l)
		}
	}
	for mode, wantErr := range map[string]bool{"nopr": false, "failed": true} {
		g, _ := fake(t, "FAKE_GH_MODE="+mode)
		if _, found, err := g.Review(ctx, wt); found || (err != nil) != wantErr {
			t.Errorf("%s: found %v err %v", mode, found, err)
		}
	}
}
