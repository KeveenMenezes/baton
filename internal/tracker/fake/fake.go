// Package fake is an in-memory tracker for tests: items, start results and PR lines from maps, calls recorded.
package fake

import (
	"context"
	"fmt"
	"strconv"
	"sync"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// Tracker answers from its maps; a ref missing from Items or Starts is an error.
type Tracker struct {
	Items  map[string]tracker.Item
	Starts map[string]tracker.Started
	Lines  map[string]string // worktree → PR line
	// Issues: the issues (Issue), the PRs by "owner/repo#n" (PR), the PR states by worktree (PRState), the
	// sub-issues by epic ref (SubIssues); CreateIssue numbers from Next (default 100).
	Issues   map[string]tracker.Issue
	PRs      map[string]tracker.PR
	States   map[string]string
	Subs     map[string][]tracker.Sub
	Next     int
	NextItem int                         // the next work item id of Create (default 900)
	Work     map[string]tracker.WorkItem // Azure work items by id (WorkItem)
	Created  []string                    // "repo title"
	Linked   []string                    // "parent child"
	mu       sync.Mutex
	Calls    []string // "item REF", "start REF", "pr WT", in order
}

var _ tracker.Tracker = (*Tracker)(nil)
var _ tracker.PRs = (*Tracker)(nil)
var _ tracker.Issues = (*Tracker)(nil)
var _ tracker.Boards = (*Tracker)(nil)

// WorkItem implements tracker.Boards.
func (f *Tracker) WorkItem(_ context.Context, id string) (tracker.WorkItem, error) {
	f.call("work-item " + id)
	if w, ok := f.Work[id]; ok {
		w.ID = id
		return w, nil
	}
	return tracker.WorkItem{}, fmt.Errorf("work item %s not readable in Azure", id)
}

func (f *Tracker) call(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, s)
}

// Item implements tracker.Tracker.
func (f *Tracker) Item(_ context.Context, ref string) (tracker.Item, error) {
	f.call("item " + ref)
	if it, ok := f.Items[ref]; ok {
		return it, nil
	}
	return tracker.Item{}, fmt.Errorf("not found: %s", ref)
}

// Start implements tracker.Tracker.
func (f *Tracker) Start(_ context.Context, ref string, _ []string) (tracker.Started, error) {
	f.call("start " + ref)
	if s, ok := f.Starts[ref]; ok {
		return s, nil
	}
	return tracker.Started{}, fmt.Errorf("could not read %s", ref)
}

// PRLine implements tracker.PRs.
func (f *Tracker) PRLine(_ context.Context, wt string) string {
	f.call("pr " + wt)
	return f.Lines[wt]
}

// Issue implements tracker.Issues.
func (f *Tracker) Issue(_ context.Context, ref string) (tracker.Issue, error) {
	f.call("issue " + ref)
	if it, ok := f.Issues[ref]; ok {
		it.Ref = ref
		return it, nil
	}
	return tracker.Issue{}, fmt.Errorf("issue not found: %s", ref)
}

// CreateIssue implements tracker.Issues.
func (f *Tracker) CreateIssue(_ context.Context, repo, title, _ string) (int, error) {
	f.call("create " + repo + " " + title)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.Next == 0 {
		f.Next = 100
	}
	n := f.Next
	f.Next++
	f.Created = append(f.Created, repo+" "+title)
	return n, nil
}

// NewIssue implements tracker.Issues (recorded as "new-issue <repo> <title>").
func (f *Tracker) NewIssue(ctx context.Context, repo, title, body string) (int, error) {
	f.call("new-issue " + repo + " " + title)
	return f.CreateIssue(ctx, repo, title, body)
}

// Create implements tracker.Boards: ids from NextItem (default 900), recorded as "create-item <type> <title> <parent>".
func (f *Tracker) Create(_ context.Context, typ, title, _, parent string) (string, error) {
	f.call("create-item " + typ + " " + title + " " + parent)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.NextItem == 0 {
		f.NextItem = 900
	}
	f.NextItem++
	return strconv.Itoa(f.NextItem - 1), nil
}

// AddSubIssue implements tracker.Issues.
func (f *Tracker) AddSubIssue(_ context.Context, parent, child string) error {
	f.call("sub " + parent + " " + child)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Linked = append(f.Linked, parent+" "+child)
	return nil
}

// SubIssues implements tracker.Issues.
func (f *Tracker) SubIssues(_ context.Context, ref string) ([]tracker.Sub, error) {
	f.call("subs " + ref)
	return f.Subs[ref], nil
}

// PR implements tracker.Issues.
func (f *Tracker) PR(_ context.Context, repo string, n int) (tracker.PR, error) {
	ref := fmt.Sprintf("%s#%d", repo, n)
	f.call("pr-view " + ref)
	if p, ok := f.PRs[ref]; ok {
		return p, nil
	}
	return tracker.PR{}, fmt.Errorf("could not read PR %s", ref)
}

// PRState implements tracker.Issues.
func (f *Tracker) PRState(_ context.Context, wt string) (state, head string) {
	f.call("pr-state " + wt)
	if f.States[wt] == "" {
		return "", ""
	}
	return f.States[wt], "pr-head"
}

// NewEpicIssue implements tracker.Issues.
func (f *Tracker) NewEpicIssue(ctx context.Context, repo, title string) (int, error) {
	return f.CreateIssue(ctx, repo, title+" [epic]", "")
}

// CloseIssue implements tracker.Issues.
func (f *Tracker) CloseIssue(_ context.Context, ref string) error {
	f.call("close " + ref)
	return nil
}

// MoveSubIssue implements tracker.Issues.
func (f *Tracker) MoveSubIssue(_ context.Context, child, from, to string) error {
	f.call("move-sub " + child + " " + from + " " + to)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Linked = append(f.Linked, to+" "+child)
	return nil
}
