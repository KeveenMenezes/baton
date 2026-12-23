package tracker

import "context"

// Issue is a GitHub issue as task new reads it: its title and the issue it is a sub-issue of.
type Issue struct {
	Ref    string // owner/repo#n
	Title  string
	State  string // open | closed
	Parent string // owner/repo#n of the parent issue ("" when none)
}

// PR is a pull request as task review reads it.
type PR struct {
	Head  string // the head branch
	Title string
}

// Sub is a sub-issue of an epic issue, as task epic sync copies it into its task.
type Sub struct {
	Ref       string // owner/repo#n
	State     string // open, closed
	Labels    string // comma-separated
	Assignees string // comma-separated logins
}

// Issues is what the life-cycle commands ask of GitHub besides Tracker: the issue behind a new task, the epic's
// issues and sub-issues, a PR's branch and the state of a branch's PR.
type Issues interface {
	Issue(ctx context.Context, ref string) (Issue, error)
	// CreateIssue opens an issue in repo and returns its number.
	CreateIssue(ctx context.Context, repo, title, body string) (int, error)
	// NewIssue opens an issue in repo assigned to the user (issue-new) and returns its number.
	NewIssue(ctx context.Context, repo, title, body string) (int, error)
	// AddSubIssue links child (owner/repo#n) as a sub-issue of parent (owner/repo#n).
	AddSubIssue(ctx context.Context, parent, child string) error
	SubIssues(ctx context.Context, ref string) ([]Sub, error)
	PR(ctx context.Context, repo string, n int) (PR, error)
	// PRState is the state of the PR of the branch checked out in worktree (MERGED, OPEN, CLOSED; "" when none) and the
	// PR's last commit.
	PRState(ctx context.Context, worktree string) (state, head string)
	// NewEpicIssue creates an epic's issue in repo: issues must be enabled there; the label "epic" is made when
	// missing and set on it.
	NewEpicIssue(ctx context.Context, repo, title string) (int, error)
	// CloseIssue closes an issue (owner/repo#n).
	CloseIssue(ctx context.Context, ref string) error
	// MoveSubIssue makes child a sub-issue of to, out of from ("" when it had no parent).
	MoveSubIssue(ctx context.Context, child, from, to string) error
}

// WorkItem is an Azure Boards work item as task new and epic sync walk it up to its epic.
type WorkItem struct {
	ID     string
	Type   string // Epic, Feature, User Story…
	Title  string
	State  string
	Parent string // the parent's id ("" when none)
}

// Boards reads a work item with its parent and creates one (Azure Boards).
type Boards interface {
	WorkItem(ctx context.Context, id string) (WorkItem, error)
	// Create makes a work item of type typ assigned to the user, under parent when given; it returns its id.
	Create(ctx context.Context, typ, title, desc, parent string) (string, error)
}
