package azure

import (
	"context"
	"encoding/json"
	"fmt"
	"path"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

var _ tracker.Boards = (*Azure)(nil)

// WorkItem implements tracker.Boards: type, title, state and the parent's id (the Hierarchy-Reverse relation).
// Ported from az_item and az_line (dotfiles task/epic.sh).
func (a *Azure) WorkItem(ctx context.Context, ref string) (tracker.WorkItem, error) {
	id, err := workItem(ref)
	if err != nil {
		return tracker.WorkItem{}, err
	}
	out, err := a.HTTP(ctx, "GET", "wit/workitems/"+id+"?$expand=relations", "", "")
	if err != nil {
		return tracker.WorkItem{}, err
	}
	var v struct {
		fields
		Relations []struct {
			Rel string `json:"rel"`
			URL string `json:"url"`
		} `json:"relations"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.Fields == nil {
		return tracker.WorkItem{}, fmt.Errorf("work item %s not readable in Azure", id)
	}
	w := tracker.WorkItem{ID: id, Type: v.str("System.WorkItemType"), Title: v.str("System.Title"), State: v.str("System.State")}
	for _, r := range v.Relations {
		if r.Rel == "System.LinkTypes.Hierarchy-Reverse" {
			w.Parent = path.Base(r.URL)
			break
		}
	}
	return w, nil
}
