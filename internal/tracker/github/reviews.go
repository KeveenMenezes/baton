package github

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

var _ tracker.Reviews = (*GitHub)(nil)

// jsonFrom drops what direnv printed before the JSON (sed -n '/^{/,$p', '/^\[/,$p').
func jsonFrom(out []byte, open string) []byte {
	s := "\n" + string(out)
	if i := strings.Index(s, "\n"+open); i >= 0 {
		return []byte(s[i+1:])
	}
	return nil
}

// lastLine is gh's answer after direnv's lines.
func lastLine(out []byte) string {
	l := strings.Split(strings.TrimSpace(string(out)), "\n")
	return strings.TrimSpace(l[len(l)-1])
}

type ghAuthor struct {
	Login string `json:"login"`
}

type ghReviewView struct {
	Number   int    `json:"number"`
	URL      string `json:"url"`
	State    string `json:"state"`
	IsDraft  bool   `json:"isDraft"`
	MergedAt string `json:"mergedAt"`
	Head     string `json:"headRefOid"`
	Reviews  []struct {
		ID          json.RawMessage `json:"id"`
		Author      ghAuthor        `json:"author"`
		Body        string          `json:"body"`
		SubmittedAt string          `json:"submittedAt"`
	} `json:"reviews"`
	Comments []struct {
		ID        json.RawMessage `json:"id"`
		Author    ghAuthor        `json:"author"`
		Body      string          `json:"body"`
		CreatedAt string          `json:"createdAt"`
	} `json:"comments"`
}

type ghInline struct {
	ID           json.RawMessage `json:"id"`
	User         ghAuthor        `json:"user"`
	Body         string          `json:"body"`
	Path         string          `json:"path"`
	Line         *int            `json:"line"`
	OriginalLine *int            `json:"original_line"`
	CreatedAt    string          `json:"created_at"`
}

// rawID is jq's (.id | tostring): a string id unquoted, a number as written.
func rawID(m json.RawMessage) string {
	var s string
	if json.Unmarshal(m, &s) == nil {
		return s
	}
	return string(m)
}

// Review implements tracker.Reviews. Ported from pr_sync (dotfiles task/cycle.sh).
func (g *GitHub) Review(ctx context.Context, wt string) (model.PR, bool, error) {
	b, err := git(ctx, wt, "branch", "--show-current")
	if err != nil || b == "" {
		return model.PR{}, false, nil
	}
	out, err := g.in(ctx, wt, "pr", "view", b, "--json", "url,number,state,isDraft,mergedAt,headRefOid,reviews,comments")
	if err != nil {
		if noPRRx.MatchString(string(out)) {
			return model.PR{}, false, nil
		}
		return model.PR{}, false, fmt.Errorf("gh pr view in %s: %s", wt, firstOf(out))
	}
	var v ghReviewView
	if err := json.Unmarshal(jsonFrom(out, "{"), &v); err != nil {
		return model.PR{}, false, fmt.Errorf("gh pr view in %s: %w", wt, err)
	}
	pr := model.PR{Number: v.Number, URL: v.URL, State: v.State, Draft: v.IsDraft, Merged: v.MergedAt != "", MergedAt: v.MergedAt, Head: v.Head,
		Comments: []model.Comment{}}
	for _, r := range v.Reviews {
		if r.Body != "" {
			pr.Comments = append(pr.Comments, model.Comment{ID: "r" + rawID(r.ID), Kind: "review", Author: r.Author.Login,
				Body: r.Body, At: r.SubmittedAt})
		}
	}
	for _, c := range v.Comments {
		pr.Comments = append(pr.Comments, model.Comment{ID: "c" + rawID(c.ID), Kind: "comment", Author: c.Author.Login,
			Body: c.Body, At: c.CreatedAt})
	}
	if out, err := g.in(ctx, wt, "api", "repos/{owner}/{repo}/pulls/"+strconv.Itoa(v.Number)+"/comments"); err == nil {
		var in []ghInline
		if json.Unmarshal(jsonFrom(out, "["), &in) == nil {
			for _, c := range in {
				line := c.Line
				if line == nil {
					line = c.OriginalLine
				}
				k := model.Comment{ID: "i" + rawID(c.ID), Kind: "inline", Author: c.User.Login, Body: c.Body, Path: c.Path, At: c.CreatedAt}
				if line != nil {
					k.Line = *line
				}
				pr.Comments = append(pr.Comments, k)
			}
		}
	}
	if out, err := g.in(ctx, wt, "api", "user", "--jq", ".login"); err == nil {
		pr.Me = lastLine(out)
	}
	return pr, true, nil
}

func firstOf(out []byte) string {
	for _, l := range strings.Split(ansiRx.ReplaceAllString(string(out), ""), "\n") {
		if !strings.HasPrefix(l, "direnv:") && !blankRx.MatchString(l) {
			return l
		}
	}
	return "failed"
}

// Reply implements tracker.Reviews. Ported from pr_drafts (dotfiles task/cycle.sh).
func (g *GitHub) Reply(ctx context.Context, wt string, n int, c model.Comment, body string) error {
	var out []byte
	var err error
	if c.Kind == "inline" {
		out, err = g.in(ctx, wt, "api", "-X", "POST", fmt.Sprintf("repos/{owner}/{repo}/pulls/%d/comments/%s/replies", n,
			strings.TrimPrefix(c.ID, "i")), "-f", "body="+body)
	} else {
		out, err = g.in(ctx, wt, "pr", "comment", strconv.Itoa(n), "--body", body)
	}
	if err != nil {
		return fmt.Errorf("reply to %s: %s", c.ID, firstOf(out))
	}
	return nil
}

// RequestReview implements tracker.Reviews. Ported from pr_drafts (dotfiles task/cycle.sh).
func (g *GitHub) RequestReview(ctx context.Context, wt string, n int, reviewer string) error {
	out, err := g.in(ctx, wt, "api", "-X", "POST", fmt.Sprintf("repos/{owner}/{repo}/pulls/%d/requested_reviewers", n),
		"-f", "reviewers[]="+reviewer)
	if err != nil {
		return fmt.Errorf("request a review from %s: %s", reviewer, firstOf(out))
	}
	return nil
}

// EditBody implements tracker.Reviews. Ported from cmd_pr_body (dotfiles task/cycle.sh).
func (g *GitHub) EditBody(ctx context.Context, wt, body string) (int, error) {
	b, err := git(ctx, wt, "branch", "--show-current")
	if err != nil || b == "" {
		return 0, nil
	}
	out, err := g.in(ctx, wt, "pr", "view", b, "--json", "url,number", "--jq", ".number")
	n, cerr := strconv.Atoi(lastLine(out))
	if err != nil || cerr != nil || n == 0 {
		return 0, nil
	}
	if out, err := g.in(ctx, wt, "pr", "edit", strconv.Itoa(n), "--body", body); err != nil {
		return n, fmt.Errorf("gh pr edit %d: %s", n, firstOf(out))
	}
	return n, nil
}
