// Package github is the tracker adapter for GitHub: it runs the gh CLI (and git, for the branch of a worktree)
// with the account of the folder, as the bash task does through direnv. The token reaches gh in its environment
// (GH_TOKEN), never on a command line.
package github

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/KeveenMenezes/baton/internal/tracker"
)

// GitHub runs Bin (TASK_GH, else gh).
type GitHub struct {
	Bin    string
	Direnv bool // TASK_DIRENV is not 0 and direnv is in PATH: gh runs with the account direnv picks for the folder
	// WorkOrgs (TASK_WORK_GH_ORGS) are the owners whose repositories take the work account (the direnv of
	// WorkDir); the rest take the personal one (the direnv of PersonalDir). Empty: the logged-in accounts are probed.
	WorkOrgs             []string
	WorkDir, PersonalDir string
	Env                  []string // the process environment (os.Environ in main)
}

// New fills the defaults: Bin gh, Direnv when direnv is in PATH and direnv is true.
func New(bin string, direnv bool) *GitHub {
	if bin == "" {
		bin = "gh"
	}
	if direnv {
		_, err := exec.LookPath("direnv")
		direnv = err == nil
	}
	return &GitHub{Bin: bin, Direnv: direnv, Env: os.Environ()}
}

var _ tracker.Tracker = (*GitHub)(nil)
var _ tracker.PRs = (*GitHub)(nil)

// env is the environment for a child: Env with the keys in set replaced (an empty value removes the key).
func (g *GitHub) env(set map[string]string) []string {
	out := make([]string, 0, len(g.Env)+len(set))
	for _, kv := range g.Env {
		k, _, _ := strings.Cut(kv, "=")
		if _, ok := set[k]; !ok {
			out = append(out, kv)
		}
	}
	for k, v := range set {
		if v != "" {
			out = append(out, k+"="+v)
		}
	}
	return out
}

// in runs gh in dir with the account direnv picks for it, stdout and stderr together (the bash gh_in … 2>&1).
// Ported from gh_in (dotfiles task/epic.sh).
func (g *GitHub) in(ctx context.Context, dir string, args ...string) ([]byte, error) {
	var c *exec.Cmd
	if g.Direnv {
		c = exec.CommandContext(ctx, "direnv", append([]string{"exec", ".", g.Bin}, args...)...)
		c.Env = g.env(map[string]string{"DIRENV_LOG_FORMAT": ""})
	} else {
		c = exec.CommandContext(ctx, g.Bin, args...)
		c.Env = g.env(nil)
	}
	c.Dir = dir
	return c.CombinedOutput()
}

// gh runs gh with the given token ("" leaves GH_TOKEN out) and returns its stdout (stderr dropped).
func (g *GitHub) gh(ctx context.Context, token string, args ...string) ([]byte, error) {
	var b bytes.Buffer
	c := exec.CommandContext(ctx, g.Bin, args...)
	c.Env = g.env(map[string]string{"GH_TOKEN": token})
	c.Stdout = &b
	err := c.Run()
	return b.Bytes(), err
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimRight(string(out), "\n"), err
}

var (
	ansiRx  = regexp.MustCompile("\x1b\\[[0-9;]*m")
	orgRx   = regexp.MustCompile("the `([^`]*)` organization")
	remote  = regexp.MustCompile(`^(https://|git@|ssh://git@)github\.com[:/]([^/]+/[^/]+)$`)
	noPRRx  = regexp.MustCompile(`(?i)no pull requests found`)
	blankRx = regexp.MustCompile(`^[[:space:]]*$`)
)

// PRLine implements tracker.PRs.
// Ported from pr_line_gh (dotfiles task/epic.sh).
func (g *GitHub) PRLine(ctx context.Context, wt string) string {
	b, err := git(ctx, wt, "branch", "--show-current")
	if err != nil || b == "" {
		return ""
	}
	base := filepath.Base(wt)
	out, err := g.in(ctx, wt, "pr", "view", b, "--json", "number,state,isDraft,reviewDecision,statusCheckRollup")
	j := string(out)
	if err != nil {
		if noPRRx.MatchString(j) {
			return ""
		}
		if strings.Contains(j, "IP allow list") { // right account, wrong network: the org only accepts listed IPs
			org := ""
			if m := orgRx.FindStringSubmatch(j); m != nil {
				org = m[1]
			}
			return fmt.Sprintf("%s: gh blocked by the %s IP allow list (VPN off?)", base, org)
		}
		first := ""
		for _, l := range strings.Split(ansiRx.ReplaceAllString(j, ""), "\n") {
			if strings.HasPrefix(l, "direnv:") || blankRx.MatchString(l) {
				continue
			}
			first = l
			break
		}
		if r := []rune(first); len(r) > 110 {
			first = string(r[:110])
		}
		return fmt.Sprintf("%s: gh failed: %s", base, first)
	}
	// what direnv printed before the JSON is dropped (sed -n '/^{/,$p')
	if i := strings.Index("\n"+j, "\n{"); i >= 0 {
		j = j[i:]
	} else {
		return ""
	}
	return prLine(base, []byte(j))
}

type prView struct {
	Number         json.Number      `json:"number"`
	State          string           `json:"state"`
	IsDraft        any              `json:"isDraft"`
	ReviewDecision any              `json:"reviewDecision"`
	Checks         []map[string]any `json:"statusCheckRollup"`
}

// present is jq's a // b: the first value that is neither null nor false.
func present(v ...any) any {
	for _, x := range v {
		if x != nil && x != false {
			return x
		}
	}
	return nil
}

// prLine is the jq of pr_line_gh: checks bad (✗n), waiting (…) or all good (✓), then the review.
func prLine(repo string, j []byte) string {
	var p prView
	d := json.NewDecoder(bytes.NewReader(j))
	d.UseNumber()
	if err := d.Decode(&p); err != nil {
		return ""
	}
	bad, wait := 0, 0
	for _, c := range p.Checks {
		s, _ := present(c["conclusion"], c["state"], "").(string)
		switch strings.ToUpper(s) {
		case "FAILURE", "ERROR", "TIMED_OUT", "CANCELLED":
			bad++
		case "", "PENDING", "IN_PROGRESS", "QUEUED", "EXPECTED":
			wait++
		}
	}
	line := fmt.Sprintf("%s #%s %s", repo, p.Number, asciiLower(p.State))
	if p.IsDraft == true {
		line += " draft"
	}
	switch {
	case len(p.Checks) == 0:
	case bad > 0:
		line += fmt.Sprintf(" ✗%d checks", bad)
	case wait > 0:
		line += " … checks"
	default:
		line += " ✓ checks"
	}
	switch {
	case p.ReviewDecision == "APPROVED":
		line += " approved"
	case p.ReviewDecision == "CHANGES_REQUESTED":
		line += " changes requested"
	case p.State == "OPEN" && p.IsDraft != true:
		line += " awaiting review"
	}
	return line
}

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// RepoOf is owner/repo of a worktree's GitHub origin ("" when it has none).
// Ported from gh_repo_of (dotfiles bin/task).
func RepoOf(ctx context.Context, dir string) string {
	u, err := git(ctx, dir, "remote", "get-url", "origin")
	if err != nil {
		return ""
	}
	m := remote.FindStringSubmatch(strings.SplitN(u, "\n", 2)[0])
	if m == nil {
		return ""
	}
	return strings.TrimSuffix(m[2], ".git")
}

// token is the GH_TOKEN for the account that owns repo: the direnv of its space's folder; "" leaves gh with its
// own active account.
// Ported from gh_use_repo_account and gh_use_account_for (dotfiles task/epic.sh, task/lib.sh).
func (g *GitHub) token(ctx context.Context, repo string) string {
	if len(g.WorkOrgs) == 0 {
		return g.probe(ctx, repo)
	}
	if !g.Direnv {
		return g.current()
	}
	dir := g.PersonalDir
	owner, _, _ := strings.Cut(repo, "/")
	for _, o := range g.WorkOrgs {
		if o == owner {
			dir = g.WorkDir
		}
	}
	c := exec.CommandContext(ctx, "direnv", "exec", ".", "printenv", "GH_TOKEN")
	c.Dir, c.Env = dir, g.env(map[string]string{"DIRENV_LOG_FORMAT": ""})
	out, err := c.Output()
	if err != nil {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

func (g *GitHub) current() string {
	for _, kv := range g.Env {
		if v, ok := strings.CutPrefix(kv, "GH_TOKEN="); ok {
			return v
		}
	}
	return ""
}

// probe: the active account if it sees repo, else the first other logged-in account that does.
func (g *GitHub) probe(ctx context.Context, repo string) string {
	if t := g.current(); t != "" {
		return t
	}
	if _, err := g.gh(ctx, "", "api", "repos/"+repo, "--silent"); err == nil {
		return ""
	}
	out, _ := g.gh(ctx, "", "auth", "status", "--json", "hosts", "--jq", `.hosts["github.com"][] | select(.active | not) | .login`)
	for _, login := range strings.Fields(string(out)) {
		t, err := g.gh(ctx, "", "auth", "token", "--user", login)
		if err != nil {
			continue
		}
		tok := strings.TrimRight(string(t), "\n")
		if _, err := g.gh(ctx, tok, "api", "repos/"+repo, "--silent"); err == nil {
			return tok
		}
	}
	return ""
}

// SplitRef splits owner/repo#n.
func SplitRef(ref string) (repo, n string, err error) {
	repo, n, ok := strings.Cut(ref, "#")
	if !ok || !strings.Contains(repo, "/") || n == "" {
		return "", "", fmt.Errorf("not a GitHub issue: %s (owner/repo#n)", ref)
	}
	return repo, n, nil
}

// Item implements tracker.Tracker.
func (g *GitHub) Item(ctx context.Context, ref string) (tracker.Item, error) {
	repo, n, err := SplitRef(ref)
	if err != nil {
		return tracker.Item{}, err
	}
	out, err := g.gh(ctx, g.token(ctx, repo), "api", "repos/"+repo+"/issues/"+n)
	if err != nil {
		return tracker.Item{}, fmt.Errorf("could not read %s", ref)
	}
	var v struct {
		Title, State string
		URL          string `json:"html_url"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return tracker.Item{}, fmt.Errorf("read %s: %w", ref, err)
	}
	return tracker.Item{Ref: ref, Title: v.Title, State: v.State, URL: v.URL}, nil
}

// trackQ is the bash GH_TRACK_Q (dotfiles bin/task), as it is: the e2e test reads gh's arguments.
const trackQ = `query($o: String!, $r: String!, $n: Int!) { viewer { login id } repository(owner: $o, name: $r) { id
    issue(number: $n) { id state assignees(first: 20) { nodes { login } } linkedBranches(first: 20) { nodes { ref { name } } } } } }`

const assignM = `mutation($i: ID!, $u: [ID!]!) { addAssigneesToAssignable(input: {assignableId: $i,
            assigneeIds: $u}) { clientMutationId } }`

const linkM = `mutation($i: ID!, $r: ID!, $o: GitObjectID!, $b: String!) { createLinkedBranch(input:
            {issueId: $i, repositoryId: $r, oid: $o, name: $b}) { linkedBranch { id } } }`

// ErrNotFound is Start's error when the issue does not exist.
var ErrNotFound = errors.New("issue not found")

// Start implements tracker.Tracker: assigns the issue to me and links the task branch to it (createLinkedBranch
// at the worktree's HEAD, so the first push fast-forwards it). The error says what to log: "could not read REF"
// or "issue not found: REF".
// Ported from tracker_github (dotfiles bin/task).
func (g *GitHub) Start(ctx context.Context, ref string, worktrees []string) (tracker.Started, error) {
	var st tracker.Started
	repo, n, err := SplitRef(ref)
	if err != nil {
		return st, err
	}
	branch, oid := "", ""
	for _, wt := range worktrees {
		if _, err := os.Stat(filepath.Join(wt, ".git")); err == nil && RepoOf(ctx, wt) == repo {
			branch, _ = git(ctx, wt, "branch", "--show-current")
			oid, _ = git(ctx, wt, "rev-parse", "HEAD")
			break
		}
	}
	tok := g.token(ctx, repo)
	owner, name, _ := strings.Cut(repo, "/")
	out, err := g.gh(ctx, tok, "api", "graphql", "-f", "query="+trackQ, "-F", "o="+owner, "-F", "r="+name, "-F", "n="+n)
	if err != nil {
		return st, fmt.Errorf("could not read %s", ref)
	}
	var q struct {
		Data struct {
			Viewer     struct{ Login, ID string }
			Repository struct {
				ID    string
				Issue *struct {
					ID        string
					Assignees struct {
						Nodes []struct{ Login string }
					}
					LinkedBranches struct {
						Nodes []struct {
							Ref struct{ Name string }
						}
					}
				}
			}
		}
	}
	if err := json.Unmarshal(out, &q); err != nil {
		return st, fmt.Errorf("could not read %s", ref)
	}
	is := q.Data.Repository.Issue
	if is == nil || is.ID == "" {
		return st, fmt.Errorf("%w: %s", ErrNotFound, ref)
	}
	me := q.Data.Viewer.Login
	var who []string
	for _, a := range is.Assignees.Nodes {
		who = append(who, a.Login)
	}
	w := strings.Join(who, ",")
	if !strings.Contains(","+w+",", ","+me+",") {
		if _, err := g.gh(ctx, tok, "api", "graphql", "-f", "query="+assignM, "-f", "i="+is.ID, "-f", "u[]="+q.Data.Viewer.ID); err == nil {
			if w != "" {
				w += ","
			}
			w += me
			st.Done = append(st.Done, "assigned to "+me)
		} else {
			st.Done = append(st.Done, "could not assign it")
		}
	}
	linked := false
	for _, b := range is.LinkedBranches.Nodes {
		linked = linked || b.Ref.Name == branch
	}
	if branch != "" && oid != "" && !linked {
		if _, err := g.gh(ctx, tok, "api", "graphql", "-f", "query="+linkM,
			"-f", "i="+is.ID, "-f", "r="+q.Data.Repository.ID, "-f", "o="+oid, "-f", "b="+branch); err == nil {
			st.Done = append(st.Done, "branch "+branch+" linked")
		} else {
			st.Done = append(st.Done, "could not link branch "+branch)
		}
	}
	st.Assignees = &w
	return st, nil
}
