package github

import (
	"context"
	"strings"
	"testing"
)

func TestIssues(t *testing.T) {
	ctx := context.Background()
	g, log := fake(t, "GH_TOKEN=x")
	is, err := g.Issue(ctx, "me/tool#12")
	if err != nil || is.Title != "Fix it" || is.State != "open" || is.Parent != "me/epics#1" {
		t.Errorf("Issue: %+v %v", is, err)
	}
	if n, err := g.CreateIssue(ctx, "me/tool", "New one", "Tracked with `task`."); n != 12 || err != nil {
		t.Errorf("CreateIssue: %d %v", n, err)
	}
	if n, err := g.NewIssue(ctx, "me/tool", "Mine", ""); n != 12 || err != nil || !strings.Contains(read(t, log), "--title Mine --body  --assignee @me") {
		t.Errorf("NewIssue: %d %v", n, err)
	}
	if err := g.AddSubIssue(ctx, "me/epics#1", "me/tool#12"); err != nil {
		t.Errorf("AddSubIssue: %v", err)
	}
	if err := g.AddSubIssue(ctx, "me/epics#1", "me/tool#99"); err == nil {
		t.Error("AddSubIssue of a missing issue succeeded")
	}
	subs, err := g.SubIssues(ctx, "me/epics#1")
	if err != nil || len(subs) != 2 || subs[0].Labels != "qa" || subs[1].State != "closed" {
		t.Errorf("SubIssues: %+v %v", subs, err)
	}
	pr, err := g.PR(ctx, "me/tool", 4)
	if err != nil || pr.Head != "feat/9/fix" || pr.Title != "Fix the thing" {
		t.Errorf("PR: %+v %v", pr, err)
	}
	if _, err := g.PR(ctx, "me/tool", 5); err == nil {
		t.Error("PR without a head accepted")
	}
	if !strings.Contains(read(t, log), "issue create --repo me/tool --title New one") {
		t.Errorf("log: %s", read(t, log))
	}
	if n, err := g.NewEpicIssue(ctx, "me/tool", "Big thing"); n != 12 || err != nil {
		t.Errorf("NewEpicIssue: %d %v", n, err)
	}
	if _, err := g.NewEpicIssue(ctx, "me/off", "Big thing"); err == nil || !strings.Contains(err.Error(), "issues disabled") {
		t.Errorf("NewEpicIssue with issues off: %v", err)
	}
	if err := g.CloseIssue(ctx, "me/tool#12"); err != nil {
		t.Errorf("CloseIssue: %v", err)
	}
	if err := g.MoveSubIssue(ctx, "me/tool#12", "me/old#2", "me/epics#1"); err != nil {
		t.Errorf("MoveSubIssue: %v", err)
	}
	for _, want := range []string{"--title Big thing --body Tracked with `task`. --label epic", "issue close 12 --repo me/tool",
		"api -X DELETE repos/me/old/issues/2/sub_issue"} {
		if !strings.Contains(read(t, log), want) {
			t.Errorf("log has no %q: %s", want, read(t, log))
		}
	}
	g2, _ := fake(t, "GH_TOKEN=x", "FAKE_GH_MODE=noparent")
	if is, err := g2.Issue(ctx, "me/tool#12"); err != nil || is.Parent != "" {
		t.Errorf("no parent: %+v %v", is, err)
	}
}

func TestPRState(t *testing.T) {
	g, _ := fake(t, "GH_TOKEN=x")
	d := repo(t) // on feat/5/x
	if s, head := g.PRState(context.Background(), d); s != "MERGED" || head != "abc123" {
		t.Errorf("PRState = %q %q", s, head)
	}
	if s, _ := g.PRState(context.Background(), t.TempDir()); s != "" {
		t.Errorf("not a repo: %q", s)
	}
}
