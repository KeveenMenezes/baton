package github

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

var _ tracker.Issues = (*GitHub)(nil)

// issueQ is the bash GH_ISSUE_Q (dotfiles bin/task).
const issueQ = `query($o: String!, $r: String!, $n: Int!) { repository(owner: $o, name: $r) { issue(number: $n) {
    title state parent { number repository { nameWithOwner } } } } }`

// Issue implements tracker.Issues. Ported from cmd_new_from_issue (dotfiles bin/task).
func (g *GitHub) Issue(ctx context.Context, ref string) (tracker.Issue, error) {
	repo, n, err := SplitRef(ref)
	if err != nil {
		return tracker.Issue{}, err
	}
	owner, name, _ := strings.Cut(repo, "/")
	out, err := g.gh(ctx, g.token(ctx, repo), "api", "graphql", "-f", "query="+issueQ, "-F", "o="+owner, "-F", "r="+name, "-F", "n="+n)
	if err != nil {
		return tracker.Issue{}, fmt.Errorf("could not read issue %s", ref)
	}
	var q struct {
		Data struct {
			Repository struct {
				Issue *struct {
					Title  string
					State  string
					Parent *struct {
						Number     int
						Repository struct{ NameWithOwner string }
					}
				}
			}
		}
	}
	if err := json.Unmarshal(out, &q); err != nil || q.Data.Repository.Issue == nil || q.Data.Repository.Issue.Title == "" {
		return tracker.Issue{}, fmt.Errorf("issue not found: %s", ref)
	}
	is := tracker.Issue{Ref: ref, Title: q.Data.Repository.Issue.Title, State: strings.ToLower(q.Data.Repository.Issue.State)}
	if p := q.Data.Repository.Issue.Parent; p != nil {
		is.Parent = p.Repository.NameWithOwner + "#" + strconv.Itoa(p.Number)
	}
	return is, nil
}

var issueURL = regexp.MustCompile(`/issues/([0-9]+)\s*$`)

// CreateIssue implements tracker.Issues. Ported from gh_issue_create (dotfiles task/epic.sh).
func (g *GitHub) CreateIssue(ctx context.Context, repo, title, body string) (int, error) {
	return g.createIssue(ctx, repo, "issue", "create", "--repo", repo, "--title", title, "--body", body)
}

// NewIssue implements tracker.Issues. Ported from issue_new_github (dotfiles bin/task).
func (g *GitHub) NewIssue(ctx context.Context, repo, title, body string) (int, error) {
	return g.createIssue(ctx, repo, "issue", "create", "--repo", repo, "--title", title, "--body", body, "--assignee", "@me")
}

func (g *GitHub) createIssue(ctx context.Context, repo string, args ...string) (int, error) {
	out, err := g.gh(ctx, g.token(ctx, repo), args...)
	m := issueURL.FindSubmatch(out)
	if err != nil || m == nil {
		return 0, fmt.Errorf("could not create the issue in %s", repo)
	}
	return strconv.Atoi(string(m[1]))
}

// AddSubIssue implements tracker.Issues. Ported from gh_add_sub_issue (dotfiles task/epic.sh).
func (g *GitHub) AddSubIssue(ctx context.Context, parent, child string) error {
	prepo, pn, err := SplitRef(parent)
	if err != nil {
		return err
	}
	crepo, cn, err := SplitRef(child)
	if err != nil {
		return err
	}
	tok := g.token(ctx, prepo)
	id, err := g.gh(ctx, tok, "api", "repos/"+crepo+"/issues/"+cn, "--jq", ".id")
	if err != nil || strings.TrimSpace(string(id)) == "" {
		return fmt.Errorf("issue not found: %s", child)
	}
	if _, err := g.gh(ctx, tok, "api", "-X", "POST", "repos/"+prepo+"/issues/"+pn+"/sub_issues",
		"-F", "sub_issue_id="+strings.TrimSpace(string(id))); err != nil {
		return fmt.Errorf("could not link %s as a sub-issue of %s", child, parent)
	}
	return nil
}

// SubIssues implements tracker.Issues. Ported from gh_sync_epic (dotfiles task/epic.sh).
func (g *GitHub) SubIssues(ctx context.Context, ref string) ([]tracker.Sub, error) {
	repo, n, err := SplitRef(ref)
	if err != nil {
		return nil, err
	}
	// the bash's jq: fields split by \x1f (an empty labels field stays a field), one sub-issue a line
	out, err := g.gh(ctx, g.token(ctx, repo), "api", "repos/"+repo+"/issues/"+n+"/sub_issues", "--paginate", "--jq",
		`.[] | [(.repository_url | split("/") | .[-2:] | join("/")) + "#" + (.number | tostring), .state,
                ([.labels[]?.name] | join(",")), ([.assignees[]?.login] | join(","))] | join("\u001f")`)
	if err != nil {
		return nil, fmt.Errorf("could not read the sub-issues of %s", ref)
	}
	var subs []tracker.Sub
	for _, l := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		f := strings.Split(l, "\x1f")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		for len(f) < 4 {
			f = append(f, "")
		}
		subs = append(subs, tracker.Sub{Ref: f[0], State: f[1], Labels: f[2], Assignees: f[3]})
	}
	return subs, nil
}

// PR implements tracker.Issues. Ported from cmd_review (dotfiles bin/task).
func (g *GitHub) PR(ctx context.Context, repo string, n int) (tracker.PR, error) {
	out, err := g.gh(ctx, g.token(ctx, repo), "pr", "view", strconv.Itoa(n), "--repo", repo, "--json", "headRefName,title")
	var v struct {
		HeadRefName, Title string
	}
	if err != nil || json.Unmarshal(out, &v) != nil || v.HeadRefName == "" {
		return tracker.PR{}, fmt.Errorf("could not read PR %s#%d", repo, n)
	}
	return tracker.PR{Head: v.HeadRefName, Title: v.Title}, nil
}

// PRState implements tracker.Issues: gh pr view in the worktree, with its folder's account.
// Ported from cmd_close (dotfiles bin/task).
func (g *GitHub) PRState(ctx context.Context, wt string) (state, head string) {
	b, err := git(ctx, wt, "branch", "--show-current")
	if err != nil || b == "" {
		return "", ""
	}
	out, err := g.in(ctx, wt, "pr", "view", b, "--json", "state,headRefOid", "-q", `.state + " " + .headRefOid`)
	if err != nil {
		return "", ""
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	state, head, _ = strings.Cut(strings.TrimSpace(lines[len(lines)-1]), " ") // direnv's lines come first
	switch state {
	case "MERGED", "OPEN", "CLOSED":
		return state, head
	}
	return "", ""
}

// NewEpicIssue implements tracker.Issues. Ported from epic_new --github, gh_require_issues and gh_issue_create
// (dotfiles task/epic.sh).
func (g *GitHub) NewEpicIssue(ctx context.Context, repo, title string) (int, error) {
	tok := g.token(ctx, repo)
	if out, err := g.gh(ctx, tok, "api", "repos/"+repo, "--jq", ".has_issues"); err != nil || strings.TrimSpace(string(out)) != "true" {
		return 0, fmt.Errorf("%s has issues disabled; enable them (gh repo edit %s --enable-issues) and run again", repo, repo)
	}
	_, _ = g.gh(ctx, tok, "label", "create", "epic", "--repo", repo, "--color", "29b8db", "--description", "task epic") // there already
	out, err := g.gh(ctx, tok, "issue", "create", "--repo", repo, "--title", title, "--body", "Tracked with `task`.", "--label", "epic")
	m := issueURL.FindSubmatch(out)
	if err != nil || m == nil {
		return 0, fmt.Errorf("could not create the issue in %s", repo)
	}
	return strconv.Atoi(string(m[1]))
}

// CloseIssue implements tracker.Issues. Ported from epic_close (dotfiles task/epic.sh).
func (g *GitHub) CloseIssue(ctx context.Context, ref string) error {
	repo, n, err := SplitRef(ref)
	if err != nil {
		return err
	}
	if _, err := g.gh(ctx, g.token(ctx, repo), "issue", "close", n, "--repo", repo); err != nil {
		return fmt.Errorf("could not close %s", ref)
	}
	return nil
}

// MoveSubIssue implements tracker.Issues. Ported from cmd_move (dotfiles task/epic.sh).
func (g *GitHub) MoveSubIssue(ctx context.Context, child, from, to string) error {
	crepo, cn, err := SplitRef(child)
	if err != nil {
		return err
	}
	trepo, tn, err := SplitRef(to)
	if err != nil {
		return err
	}
	tok := g.token(ctx, trepo)
	id, err := g.gh(ctx, tok, "api", "repos/"+crepo+"/issues/"+cn, "--jq", ".id")
	if err != nil || strings.TrimSpace(string(id)) == "" {
		return fmt.Errorf("issue not found: %s", child)
	}
	cid := strings.TrimSpace(string(id))
	if frepo, fn, err := SplitRef(from); err == nil { // not linked there any more: nothing to undo
		_, _ = g.gh(ctx, tok, "api", "-X", "DELETE", "repos/"+frepo+"/issues/"+fn+"/sub_issue", "-F", "sub_issue_id="+cid)
	}
	if _, err := g.gh(ctx, tok, "api", "-X", "POST", "repos/"+trepo+"/issues/"+tn+"/sub_issues", "-F", "sub_issue_id="+cid); err != nil {
		return fmt.Errorf("could not link %s as a sub-issue of %s", child, to)
	}
	return nil
}
