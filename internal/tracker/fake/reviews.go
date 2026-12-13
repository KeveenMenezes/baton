package fake

import (
	"context"
	"errors"
	"fmt"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

var _ tracker.Reviews = (*Reviews)(nil)

// Reviews answers the PR round from PRs (worktree → its PR; missing: no PR); a worktree in Fail makes gh fail.
// What would reach GitHub is recorded in Posted: "reply WT#N ID BODY", "review WT#N WHO", "body WT BODY".
type Reviews struct {
	PRs    map[string]model.PR
	Fail   map[string]bool
	Posted []string
}

// Review implements tracker.Reviews.
func (r *Reviews) Review(_ context.Context, wt string) (model.PR, bool, error) {
	if r.Fail[wt] {
		return model.PR{}, false, errors.New("gh failed")
	}
	pr, ok := r.PRs[wt]
	return pr, ok, nil
}

// Reply implements tracker.Reviews.
func (r *Reviews) Reply(_ context.Context, wt string, n int, c model.Comment, body string) error {
	if r.Fail[wt] {
		return errors.New("gh failed")
	}
	r.Posted = append(r.Posted, fmt.Sprintf("reply %s#%d %s %s", wt, n, c.ID, body))
	return nil
}

// RequestReview implements tracker.Reviews.
func (r *Reviews) RequestReview(_ context.Context, wt string, n int, who string) error {
	r.Posted = append(r.Posted, fmt.Sprintf("review %s#%d %s", wt, n, who))
	return nil
}

// EditBody implements tracker.Reviews.
func (r *Reviews) EditBody(_ context.Context, wt, body string) (int, error) {
	pr, ok := r.PRs[wt]
	if !ok {
		return 0, nil
	}
	r.Posted = append(r.Posted, fmt.Sprintf("body %s %s", wt, body))
	return pr.Number, nil
}
