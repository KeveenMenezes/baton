package config

import (
	"reflect"
	"testing"
)

func TestLifeEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	// The bash task passes its spaces by position (BATON_ROOTS); the file's spaces fill what it leaves out.
	l := lifeEnv(env(map[string]string{"BATON_REPOS": "/w/projects:/p/projects", "TASK_TRACKER": "0"}), nil,
		[]string{"work", "personal"}, []string{"/w/tasks", "/p/tasks"}, "/boot.sh")
	want := Life{
		Repos: []string{"/w/projects", "/p/projects"}, Prefixes: []string{"feature", "feat"},
		Inboxes: []string{"/w/Inbox.md", "/p/Inbox.md"}, Trackers: []string{"azure", "github"},
		Bootstrap: "/boot.sh",
	}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("BATON_ROOTS:\n got %+v\nwant %+v", l, want)
	}
	l = lifeEnv(env(map[string]string{"BATON_BRANCH_PREFIXES": "x", "BATON_INBOXES": "/in.md"}),
		[]Space{{Repos: "/r", BranchPrefix: "fix", Tracker: "none"}}, []string{"acme"}, []string{"/a/tasks"}, "")
	if l.Repos[0] != "/r" || l.Prefixes[0] != "x" || l.Inboxes[0] != "/in.md" || l.Trackers[0] != "none" || !l.Tracking {
		t.Errorf("file spaces: %+v", l)
	}
	// the space's inbox, when the environment names none
	l = lifeEnv(env(nil), []Space{{Inbox: "/a/In.md"}}, []string{"acme"}, []string{"/a/tasks"}, "")
	if l.Inboxes[0] != "/a/In.md" || l.Bootstrap != "" {
		t.Errorf("space inbox: %+v", l)
	}
}
