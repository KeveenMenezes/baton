package config

import (
	"path/filepath"
	"strings"
)

// Life is what the life-cycle commands (new, add-repo, close, capture, epic new) take per space: each list is by
// position, as Roots. With BATON_ROOTS (the bash task) the lists come from the environment too (BATON_REPOS,
// BATON_BRANCH_PREFIXES, BATON_INBOXES, colon-separated, by position); else from the config's spaces.
type Life struct {
	Repos    []string // the main clones of each space (task new --repo <name> uses <repos>/<name>)
	Prefixes []string // the branch prefix task new creates: <prefix>/<ticket>/<slug>; default feature (feat in a space named personal)
	Inboxes  []string // task capture's file outside a task; default the space root's parent's Inbox.md
	Trackers []string // github | azure | none: the config's tracker; default azure for a space named work, else github
	// Bootstrap is run in every new worktree (dependencies, .env links): TASK_BOOTSTRAP, default
	// <dotfiles>/herdr/plugins/workflow/worktree-bootstrap.sh (skipped when the file is missing).
	Bootstrap string
	Templates string // the templates' folder until they are embedded: TASK_TEMPLATES, default <dotfiles>/task/templates
	Tracking  bool   // TASK_TRACKER is not 0: task new assigns the issue / work item and marks it started
	Hooks     string // the bash hooks' folder settings.json names until baton runs them: TASK_HOOK_DIR, default <dotfiles>/task/hooks
}

// lifeEnv resolves Life; spaces is nil under BATON_ROOTS.
func lifeEnv(getenv func(string) string, spaces []Space, names, roots []string, dotfiles string) Life {
	l := Life{
		Bootstrap: first(getenv("TASK_BOOTSTRAP"), filepath.Join(dotfiles, "herdr", "plugins", "workflow", "worktree-bootstrap.sh")),
		Templates: first(getenv("TASK_TEMPLATES"), filepath.Join(dotfiles, "task", "templates")),
		Hooks:     first(getenv("TASK_HOOK_DIR"), filepath.Join(dotfiles, "task", "hooks")),
		Tracking:  getenv("TASK_TRACKER") != "0",
	}
	split := func(k string) []string {
		if v := getenv(k); v != "" {
			return strings.Split(v, ":")
		}
		return nil
	}
	repos, prefixes, inboxes := split("BATON_REPOS"), split("BATON_BRANCH_PREFIXES"), split("BATON_INBOXES")
	for i, root := range roots {
		name := at(names, i)
		var sp Space
		if i < len(spaces) {
			sp = spaces[i]
		}
		prefix := "feature"
		if name == "personal" {
			prefix = "feat"
		}
		tr := "github"
		if name == "work" {
			tr = "azure"
		}
		l.Repos = append(l.Repos, first(at(repos, i), sp.Repos))
		l.Prefixes = append(l.Prefixes, first(at(prefixes, i), sp.BranchPrefix, prefix))
		l.Inboxes = append(l.Inboxes, first(at(inboxes, i), filepath.Join(filepath.Dir(filepath.Clean(root)), "Inbox.md")))
		l.Trackers = append(l.Trackers, first(sp.Tracker, tr))
	}
	return l
}
