package board

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
)

// Task is what the caller read about one task.
type Task struct {
	ID, Space, Dir string
	FM             func(key string) string // the note's front matter
	Next           string                  // first line of the agent's part of Next step
	Repos          []string                // subfolders that are repositories
	Accept         string                  // "N/M" passing; "" when the task has no criteria
	State          model.State             // in today's words; zero when the task has none
	IdleS          int64
	Merged         bool     // in ship, and the round's pull requests are all merged
	NotClosed      bool     // finished, its worktrees still there
	Worktrees      []string // with --pr: the worktrees whose PR lines status shows
}

// Roles is the role → agent status of one task, in the order the bash prints them; "" is null.
type Roles struct {
	Implementer, Tester, Reviewer string
	Keep                          bool // keep the nulls (list) instead of dropping them (status)
}

// MarshalJSON writes {implementer, tester, reviewer} in that order, with nulls only when Keep.
func (r Roles) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	n := 0
	for _, kv := range r.entries(true) {
		if kv[1] == "" && !r.Keep {
			continue
		}
		if n > 0 {
			b.WriteByte(',')
		}
		n++
		b.WriteString(strconv.Quote(kv[0]) + ":")
		if kv[1] == "" {
			b.WriteString("null")
		} else {
			b.WriteString(quote(kv[1]))
		}
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

func (r Roles) entries(all bool) [][2]string {
	out := [][2]string{{"implementer", r.Implementer}, {"tester", r.Tester}, {"reviewer", r.Reviewer}}
	if all {
		return out
	}
	kept := out[:0]
	for _, kv := range out {
		if kv[1] != "" {
			kept = append(kept, kv)
		}
	}
	return kept
}

// Label is a task's old label, "6424 · inatividade" for "6424-inatividade" (the id when it has no number first).
// Ported from task_label (dotfiles bin/task).
func Label(id string) string {
	if m := labelRx.FindStringSubmatch(id); m != nil {
		return m[1] + " · " + m[2]
	}
	return id
}

// WSLabel is the task workspace's label: the id split after its number ("8880 migracao-plataforma").
// Ported from task_wslabel (dotfiles bin/task).
func WSLabel(id string) string {
	if m := wsRx.FindStringSubmatch(id); m != nil {
		return m[1] + " " + m[2]
	}
	return id
}

var (
	labelRx  = regexp.MustCompile(`^([0-9]+)-(.+)$`)
	wsRx     = regexp.MustCompile(`^([^0-9]*[0-9]+)-(.+)$`)
	stageSfx = regexp.MustCompile(`^((build|check|ship|plan|dev|review|test|docs|pr)( r[0-9]+)?|stage not set|paused)$`)
)

// Labeled says whether a workspace label is l, or l followed by " · " and a stage ("6424 · x · dev", "… · pr r2").
// Ported from LABEL_JQ (dotfiles task/lib.sh).
func Labeled(s, l string) bool {
	return s == l || (strings.HasPrefix(s, l+" · ") && stageSfx.MatchString(s[len(l)+len(" · "):]))
}

// taskWS says whether a workspace is the task's: its old label (maybe with a stage) or its new one.
// Ported from TASK_WS_JQ (dotfiles task/lib.sh).
func taskWS(w mux.Workspace, old, nw string) bool { return Labeled(w.Label, old) || w.Label == nw }

// TaskWorkspace finds the task's own workspace (the workspace-per-task layout): its new or old label.
// Ported from task_ws (dotfiles task/layout.sh).
func TaskWorkspace(snap mux.Snapshot, id string) (mux.Workspace, bool) {
	old, nw := Label(id), WSLabel(id)
	for _, w := range snap.Workspaces {
		if taskWS(w, old, nw) {
			return w, true
		}
	}
	return mux.Workspace{}, false
}

// EpicWorkspace finds an epic's control workspace: "controller" in the epic's group (its short name, or the old
// long label as the group), or a workspace labeled with the old long label. Ported from EPIC_WS_JQ / epic_ws
// (dotfiles task/lib.sh, task/epic.sh).
func EpicWorkspace(snap mux.Snapshot, label, short string) (mux.Workspace, bool) {
	for _, w := range snap.Workspaces {
		if w.Label == label || (w.Label == "controller" && (w.Group == short || w.Group == label)) {
			return w, true
		}
	}
	return mux.Workspace{}, false
}

// sessionStatus is the status of the agent whose session is s ("" when none).
func sessionStatus(snap mux.Snapshot, s string) string {
	if s == "" {
		return ""
	}
	for _, a := range snap.Agents {
		if a.Session == s {
			return a.Status
		}
	}
	return ""
}

func roles(t Task, snap mux.Snapshot, keep bool) Roles {
	return Roles{
		Implementer: sessionStatus(snap, t.FM("session_implementer")),
		Tester:      sessionStatus(snap, t.FM("session_tester")),
		Reviewer:    sessionStatus(snap, t.FM("session_reviewer")),
		Keep:        keep,
	}
}

// Active normalizes a task's status for status: active (or the older ativa) → "active", done → "done" (shown only
// with --all), anything else → "" (not shown).
func Active(s string) string {
	switch s {
	case "active", "ativa":
		return "active"
	case "done":
		return "done"
	}
	return ""
}

// sortRows is jq's sort_by(.space, .epic, .id) (stable, by code point).
func sortRows[T any](rows []T, key func(T) [3]string) {
	sort.SliceStable(rows, func(i, j int) bool {
		a, b := key(rows[i]), key(rows[j])
		for k := range a {
			if a[k] != b[k] {
				return a[k] < b[k]
			}
		}
		return false
	})
}

// cut is jq's .[0:n] on a string: the first n code points.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
