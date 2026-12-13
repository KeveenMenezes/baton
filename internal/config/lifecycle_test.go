package config

import (
	"reflect"
	"testing"
)

func TestLifeEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	// The bash task passes its spaces by position (BATON_ROOTS); the file's spaces fill what it leaves out.
	l := lifeEnv(env(map[string]string{"BATON_REPOS": "/w/projects:/p/projects", "TASK_TRACKER": "0"}), nil,
		[]string{"work", "personal"}, []string{"/w/tasks", "/p/tasks"}, "/d")
	want := Life{
		Repos: []string{"/w/projects", "/p/projects"}, Prefixes: []string{"feature", "feat"},
		Inboxes: []string{"/w/Inbox.md", "/p/Inbox.md"}, Trackers: []string{"azure", "github"},
		Bootstrap: "/d/herdr/plugins/workflow/worktree-bootstrap.sh", Templates: "/d/task/templates", Hooks: "/d/task/hooks",
	}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("BATON_ROOTS:\n got %+v\nwant %+v", l, want)
	}
	l = lifeEnv(env(map[string]string{"BATON_BRANCH_PREFIXES": "x", "BATON_INBOXES": "/in.md"}),
		[]Space{{Repos: "/r", BranchPrefix: "fix", Tracker: "none"}}, []string{"acme"}, []string{"/a/tasks"}, "/d")
	if l.Repos[0] != "/r" || l.Prefixes[0] != "x" || l.Inboxes[0] != "/in.md" || l.Trackers[0] != "none" || !l.Tracking {
		t.Errorf("file spaces: %+v", l)
	}
}
