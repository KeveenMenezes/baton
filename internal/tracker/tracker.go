// Package tracker is the port to where work items live upstream (GitHub issues and PRs, Azure Boards).
// Adapters live in subpackages (tracker/github, tracker/azure); the core never calls gh or az directly.
// tracker/prcache keeps the PR lines between lookups; tracker/fake stands in for both in tests.
package tracker

import (
	"context"
	"strings"
)

// Item is a work item or issue as the board shows it.
type Item struct {
	Ref   string `json:"ref"` // owner/repo#n, AB#id
	Title string `json:"title"`
	State string `json:"state"` // the tracker's own state name
	URL   string `json:"url"`
}

// Started is what Start did, for the task's Log.
type Started struct {
	Done      []string // what changed or failed, in order ("assigned to me", "branch x linked")
	State     string   // the state after (Azure)
	Assignees *string  // who has it now (GitHub: TASK.md's upstream_assignees); nil when the tracker does not say
}

// Tracker reads upstream work items and starts one when its task opens (assign to me, move to in progress).
type Tracker interface {
	Item(ctx context.Context, ref string) (Item, error)
	// Start assigns the item to me and marks it started; worktrees are the task's repositories (GitHub links
	// the task branch of the one on the issue's repository).
	Start(ctx context.Context, ref string, worktrees []string) (Started, error)
}

// PRs reads the pull request of a worktree's branch.
type PRs interface {
	// PRLine is "repo #n state [draft] checks review" ("" when the branch has no PR, or a "repo: gh …" line
	// when the lookup failed).
	PRLine(ctx context.Context, worktree string) string
}

// IsGitHub says whether a ticket is a GitHub issue (owner/repo#n, as the bash glob */*#*).
func IsGitHub(ticket string) bool {
	i := strings.Index(ticket, "/")
	return i >= 0 && strings.Contains(ticket[i+1:], "#")
}

// IsWorkItem says whether a ticket is an Azure work item id (digits only).
func IsWorkItem(ticket string) bool {
	if ticket == "" {
		return false
	}
	for _, r := range ticket {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
