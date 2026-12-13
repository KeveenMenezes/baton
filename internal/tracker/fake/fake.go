// Package fake is an in-memory tracker for tests: items, start results and PR lines from maps, calls recorded.
package fake

import (
	"context"
	"fmt"
	"sync"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// Tracker answers from its maps; a ref missing from Items or Starts is an error.
type Tracker struct {
	Items  map[string]tracker.Item
	Starts map[string]tracker.Started
	Lines  map[string]string // worktree → PR line
	mu     sync.Mutex
	Calls  []string // "item REF", "start REF", "pr WT", in order
}

var _ tracker.Tracker = (*Tracker)(nil)
var _ tracker.PRs = (*Tracker)(nil)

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
