package tracker

import (
	"context"

	"github.com/KeveenMenezes/baton/internal/model"
)

// Reviews is the PR round on GitHub: the PR of a worktree's branch with its comments, and what the user posts back
// (always after the user said so: the d key, or --post --yes). Ported from pr_sync, pr_drafts and cmd_pr_body
// (dotfiles task/cycle.sh).
type Reviews interface {
	// Review is the PR of the branch checked out in wt (Repo left empty: the caller names it), with the reviews'
	// bodies, the conversation comments and the inline comments, and the login gh answers as (Me). found is false
	// when the branch has no PR; err when gh failed (no VPN, no account…).
	Review(ctx context.Context, wt string) (pr model.PR, found bool, err error)
	// Reply answers a comment of PR n in wt's repository: an inline one in its thread, the rest on the PR.
	Reply(ctx context.Context, wt string, n int, c model.Comment, body string) error
	// RequestReview asks reviewer for a review of PR n again.
	RequestReview(ctx context.Context, wt string, n int, reviewer string) error
	// EditBody replaces the description of the PR of wt's branch; n is 0 (and err nil) when the branch has none.
	EditBody(ctx context.Context, wt, body string) (n int, err error)
}
