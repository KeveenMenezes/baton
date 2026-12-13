// Package tracker is the port to where work items live upstream (GitHub issues and PRs, Azure Boards).
// Adapters live in subpackages (tracker/github, tracker/azure); the core never calls gh or az directly.
package tracker

import "context"

// Item is a work item or issue as the board shows it.
type Item struct {
	Ref   string // owner/repo#n, AB#id
	Title string
	State string // the tracker's own state name
	URL   string
}

// Tracker reads (and, only with the user's approval, updates) upstream work items.
type Tracker interface {
	Item(ctx context.Context, ref string) (Item, error)
	Start(ctx context.Context, ref string) (state string, err error) // assign to me and move to in progress
}
