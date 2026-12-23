package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
)

// What the cycle panel shows of a PR round: the colleagues' new comments, the PRs' state and the drafts waiting
// for the user (.task/pr.json, pr-seen.json and drafts/, written by the bash pr_sync and the implementer).

// Round is a task's PR round as the panel shows it.
type Round struct {
	Present     bool      // pr.json is there and not empty
	NewComments int       // by others, not sent to the implementer yet
	Merged      bool      // the round's pull requests are all merged (cycle.Merged)
	Stale       bool      // the last sync failed
	At          time.Time // pr.json's mtime
}

type prFile struct {
	PRs []struct {
		Me       string `json:"me"`
		Merged   bool   `json:"merged"`
		MergedAt string `json:"merged_at"`
		Comments []struct {
			ID     any    `json:"id"` // a string; any so that an odd id does not hide the round
			Author string `json:"author"`
		} `json:"comments"`
	} `json:"prs"`
	Stale bool `json:"stale"`
}

// PRRound reads the round. Ported from pr_new_comments and the PR lines of cycle_frame (dotfiles task/cycle.sh).
func PRRound(dir string, st model.State) Round {
	var r Round
	p := Path(dir, PRFile)
	fi, err := os.Stat(p)
	if err != nil || fi.Size() == 0 {
		return r
	}
	r.Present, r.At = true, fi.ModTime()
	var f prFile
	if b, err := os.ReadFile(p); err != nil || json.Unmarshal(b, &f) != nil {
		return r
	}
	seen := map[string]bool{}
	var ids []any
	if b, err := os.ReadFile(Path(dir, "pr-seen.json")); err == nil && json.Unmarshal(b, &ids) == nil {
		for _, id := range ids {
			seen[fmt.Sprint(id)] = true
		}
	}
	r.Stale = f.Stale
	prs := make([]model.PR, 0, len(f.PRs))
	for _, pr := range f.PRs {
		prs = append(prs, model.PR{Merged: pr.Merged, MergedAt: pr.MergedAt})
		for _, c := range pr.Comments {
			if c.Author != pr.Me && !seen[fmt.Sprint(c.ID)] {
				r.NewComments++
			}
		}
	}
	r.Merged = cycle.Merged(st, prs)
	return r
}

// Drafts lists the drafts as pr_drafts does ("reply <cid>: <the first 120 bytes>", "nudge (copied, not posted):
// …"), with the number of replies and whether a nudge is there. Ported from pr_drafts (dotfiles task/cycle.sh).
func Drafts(dir string) (lines []string, replies int, nudge bool) {
	d := filepath.Join(dir, ".task", "drafts")
	files, _ := filepath.Glob(filepath.Join(d, "reply-*.md"))
	sort.Strings(files)
	for _, f := range files {
		cid := strings.TrimPrefix(strings.TrimSuffix(filepath.Base(f), ".md"), "reply-")
		lines = append(lines, "reply "+cid+": "+head120(f))
	}
	n := filepath.Join(d, "nudge.md")
	if isFile(n) {
		lines = append(lines, "nudge (copied, not posted): "+head120(n))
	}
	return lines, len(files), isFile(n)
}

// head120 is head -c 120 | tr '\n' ' '.
func head120(p string) string {
	b, _ := os.ReadFile(p)
	if len(b) > 120 {
		b = b[:120]
		for len(b) > 0 && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	return strings.ReplaceAll(string(b), "\n", " ")
}
