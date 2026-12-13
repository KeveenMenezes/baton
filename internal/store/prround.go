package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/model"
)

// The PR round's files in a task's .task/ (the same the bash pr_* functions read and write):
//   pr.json          the PRs and their comments (PRs reads it)
//   pr-seen.json     ids of the comments already sent to the implementer
//   pr-posted.json   the last time replies were posted and review re-requested (Posted)
//   drafts/          reply-<comment id>.md (posted with a), nudge.md (copied, never posted); sent/ keeps them
// Ported from the PR round of dotfiles task/cycle.sh.

const (
	prSeenFile   = "pr-seen.json"
	prPostedFile = "pr-posted.json"
)

func (s *Store) writeJSON(dir, name string, v any) error {
	p, unlock, err := s.lockCycle(dir, name)
	if err != nil {
		return err
	}
	defer unlock()
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	return writeAtomicMode(p, append(b, '\n'), "."+strings.TrimSuffix(name, ".json")+".", 0o644)
}

// WritePRs replaces the task's pr.json.
func (s *Store) WritePRs(dir string, p model.PRs) error {
	for i := range p.PRs {
		if p.PRs[i].Comments == nil {
			p.PRs[i].Comments = []model.Comment{}
		}
	}
	if p.PRs == nil {
		p.PRs = []model.PR{}
	}
	return s.writeJSON(dir, PRFile, p)
}

// MarkPRsStale keeps the last good pr.json, marked stale (gh failed). It says whether there was one.
func (s *Store) MarkPRsStale(dir string) (bool, error) {
	if fi, err := os.Stat(Path(dir, PRFile)); err != nil || fi.Size() == 0 {
		return false, nil
	}
	p, err := s.PRs(dir)
	if err != nil {
		return true, err
	}
	p.Stale = true
	return true, s.writeJSON(dir, PRFile, p)
}

// PRSeen is the ids of the comments already sent to the implementer.
func PRSeen(dir string) []string {
	var ids []string
	b, _ := os.ReadFile(Path(dir, prSeenFile))
	_ = json.Unmarshal(b, &ids)
	return ids
}

// AddPRSeen adds ids to the comments already sent (sorted, once each: jq's unique).
func (s *Store) AddPRSeen(dir string, ids []string) error {
	set := map[string]bool{}
	for _, i := range append(PRSeen(dir), ids...) {
		set[i] = true
	}
	all := make([]string, 0, len(set))
	for i := range set {
		all = append(all, i)
	}
	sort.Strings(all)
	return s.writeJSON(dir, prSeenFile, all)
}

// PostedPR is one PR the user replied on, with the people asked to review it again.
type PostedPR struct {
	PR        string   `json:"pr"` // repo#n
	Reviewers []string `json:"reviewers"`
}

// Posted is pr-posted.json: when the replies went out (Unix time) and to whom.
type Posted struct {
	At        int64      `json:"at"`
	PRs       []PostedPR `json:"prs,omitempty"`
	Reviewers []string   `json:"reviewers"`
	Repo      string     `json:"repo"`
	Number    int        `json:"number"`
}

// ReadPosted reads pr-posted.json (ok false when there is none).
func ReadPosted(dir string) (Posted, bool) {
	var p Posted
	b, err := os.ReadFile(Path(dir, prPostedFile))
	if err != nil || len(b) == 0 || json.Unmarshal(b, &p) != nil {
		return Posted{}, false
	}
	return p, true
}

// WritePosted replaces pr-posted.json.
func (s *Store) WritePosted(dir string, p Posted) error { return s.writeJSON(dir, prPostedFile, p) }

// Draft is a draft in .task/drafts/: a reply (ID the comment's id) or the nudge (ID "").
type Draft struct {
	ID, Path, Text string
}

// DraftFiles lists the reply drafts (by name) and the nudge (nil when none), to post them.
func DraftFiles(dir string) (replies []Draft, nudge *Draft) {
	d := filepath.Join(dir, ".task", "drafts")
	ms, _ := filepath.Glob(filepath.Join(d, "reply-*.md"))
	sort.Strings(ms)
	for _, m := range ms {
		b, _ := os.ReadFile(m)
		replies = append(replies, Draft{ID: strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "reply-"), ".md"),
			Path: m, Text: string(b)})
	}
	if b, err := os.ReadFile(filepath.Join(d, "nudge.md")); err == nil {
		nudge = &Draft{Path: filepath.Join(d, "nudge.md"), Text: string(b)}
	}
	return replies, nudge
}

// SendDraft moves a draft that went out to drafts/sent/<unix time>-<name>.
func SendDraft(d Draft, now time.Time) error {
	sent := filepath.Join(filepath.Dir(d.Path), "sent")
	if err := os.MkdirAll(sent, 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", sent, err)
	}
	return rename(d.Path, filepath.Join(sent, fmt.Sprintf("%d-%s", now.Unix(), filepath.Base(d.Path))))
}

// WriteNudge drafts the nudge (drafts/nudge.md).
func WriteNudge(dir, text string) error {
	return writeAtomicMode(filepath.Join(dir, ".task", "drafts", "nudge.md"), []byte(text+"\n"), ".nudge.", 0o644)
}
