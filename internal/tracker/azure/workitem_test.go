package azure

import (
	"context"
	"testing"
)

// Ported from az_line (dotfiles task/epic.sh): type, title, state and the parent of the Hierarchy-Reverse relation.
func TestWorkItem(t *testing.T) {
	a, _, _ := fake(t)
	ctx := context.Background()
	w, err := a.WorkItem(ctx, "AB#122")
	if err != nil || w.Type != "User Story" || w.Title != "Fix it" || w.State != "Active" || w.Parent != "90" {
		t.Errorf("WorkItem(122) = %+v, %v", w, err)
	}
	if w, err := a.WorkItem(ctx, "120"); err != nil || w.Parent != "" || w.State != "New" {
		t.Errorf("WorkItem(120) = %+v, %v", w, err)
	}
	if _, err := a.WorkItem(ctx, "404"); err == nil {
		t.Error("a missing work item read")
	}
}
