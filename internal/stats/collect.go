package stats

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Targets are the goals the text checks against (TARGETS in stats.py).
var Targets = obj{{"avg_ctx", 150_000}, {"compactions", 3}, {"in_task_share", pyFloat(0.8)}, {"controller_avg_ctx", 100_000}}

const (
	targetAvgCtx     = 150_000
	targetCompact    = 3
	targetInTask     = 0.8
	targetController = 100_000
)

// Options is what one run reads: the roots (TASK_ROOTS) and their vaults by position (BATON_NOTES), the runtime's folders (TASK_CLAUDE_DIRS), the window
// (--days; Days stays an int in the JSON unless it was given, as argparse leaves its default alone) and the clock.
type Options struct {
	Roots      []string
	Vaults     []string
	ClaudeDirs []string
	Home       string
	Days       float64
	DaysGiven  bool
	Now        time.Time
}

// Session is one main session's row.
type Session struct {
	ID, Account, Where, Place, Role, Cwd string
	Usage
	SubagentCtx int64
}

// Report is what `stats` prints: the summary and the sessions, largest first.
type Report struct {
	Summary  obj
	Sessions []Session
	days     any
	tasks    []taskRow
	calls    obj // by subcommand
	byRole   []kv
}

// glob is Python's glob.glob(dir/*) on one level: the directory's own order, hidden names left out.
func glob(dir string) []string {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	names, _ := f.Readdirnames(-1)
	_ = f.Close()
	var out []string
	for _, n := range names {
		if !strings.HasPrefix(n, ".") {
			out = append(out, filepath.Join(dir, n))
		}
	}
	return out
}

// globDirs is glob(dir/*/name): the subfolders (links followed) that hold name.
func globDirs(dir, name string) []string {
	var out []string
	for _, d := range glob(dir) {
		if _, err := os.Lstat(filepath.Join(d, name)); err == nil {
			out = append(out, d)
		}
	}
	return out
}

// note is a task's or an epic's note: its id, the folder its sessions run in (the task folder, or the code folder of
// a note in a vault), the note and the folder of its .task/.
type note struct{ id, dir, md, noteDir string }

// vaultOf is the vault of root i ("" when none).
func (o Options) vaultOf(i int) string {
	if i < len(o.Vaults) {
		return o.Vaults[i]
	}
	return ""
}

// tasksIn lists the tasks of a root: the vault's notes (<vault>/tasks/<id>/<id>.md), then the old task folders
// (<root>/<id>/TASK.md, links included) not in the vault (ADR 0007).
func tasksIn(root, vault string) []note {
	var out []note
	seen := map[string]bool{}
	if vault != "" {
		for _, d := range glob(filepath.Join(vault, "tasks")) {
			id := filepath.Base(d)
			if md := filepath.Join(d, id+".md"); isRegular(md) {
				out = append(out, note{id, filepath.Join(root, id), md, d})
				seen[id] = true
			}
		}
	}
	for _, d := range globDirs(root, "TASK.md") {
		if id := filepath.Base(d); !seen[id] {
			out = append(out, note{id, d, filepath.Join(d, "TASK.md"), d})
		}
	}
	return out
}

// epicsIn is tasksIn for epics: <vault>/epics/<id>/<id>.md, then <root>/_epics/<id>/EPIC.md.
func epicsIn(root, vault string) []note {
	var out []note
	seen := map[string]bool{}
	if vault != "" {
		for _, d := range glob(filepath.Join(vault, "epics")) {
			id := filepath.Base(d)
			if md := filepath.Join(d, id+".md"); isRegular(md) {
				out = append(out, note{id, filepath.Join(root, "_epics", id), md, d})
				seen[id] = true
			}
		}
	}
	for _, d := range globDirs(filepath.Join(root, "_epics"), "EPIC.md") {
		if id := filepath.Base(d); !seen[id] {
			out = append(out, note{id, d, filepath.Join(d, "EPIC.md"), d})
		}
	}
	return out
}

func isRegular(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.Mode().IsRegular()
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func isLink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

var fmLine = regexp.MustCompile(`^([A-Za-z_]+):\s*(.*)$`)

// frontMatter is front_matter (stats.py): key: value lines between the --- fences, values stripped of spaces and
// quotes; a later key wins.
func frontMatter(path string) map[string]string {
	fm := map[string]string{}
	text, err := readText(path)
	if err != nil {
		return fm
	}
	lines := strings.Split(text, "\n")
	if lines[0] != "---" {
		return fm
	}
	for _, l := range lines[1:] {
		if l == "---" {
			break
		}
		if m := fmLine.FindStringSubmatch(l); m != nil {
			fm[m[1]] = strings.Trim(strings.TrimFunc(m[2], isPySpace), `"`)
		}
	}
	return fm
}

// fmKeys is the front matter's keys in file order (a dict's order), each once.
func fmKeys(path string) []string {
	text, err := readText(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(text, "\n")
	if lines[0] != "---" {
		return nil
	}
	var keys []string
	seen := map[string]bool{}
	for _, l := range lines[1:] {
		if l == "---" {
			break
		}
		if m := fmLine.FindStringSubmatch(l); m != nil && !seen[m[1]] {
			seen[m[1]] = true
			keys = append(keys, m[1])
		}
	}
	return keys
}

type role struct{ kind, id, role string }
type place struct{ dir, kind, id string }

// indexRoles is index_roles: session uuid → role; folder → (kind, id), in glob order.
func indexRoles(o Options) (map[string]role, []place) {
	bySession := map[string]role{}
	var byDir []place
	for i, root := range o.Roots {
		for _, t := range tasksIn(root, o.vaultOf(i)) {
			if isLink(t.dir) { // an old name left by task relink --rename
				continue
			}
			tid, md := t.id, t.md
			byDir = append(byDir, place{t.dir, "task", tid})
			fm := frontMatter(md)
			for _, k := range fmKeys(md) {
				for _, prefix := range []string{"session_", "previous_"} {
					if v := fm[k]; strings.HasPrefix(k, prefix) && v != "" {
						for _, sid := range strings.Split(v, ",") {
							bySession[strings.TrimFunc(sid, isPySpace)] = role{"task", tid, k[len(prefix):]}
						}
					}
				}
			}
		}
		for _, ep := range epicsIn(root, o.vaultOf(i)) {
			eid := ep.id
			byDir = append(byDir, place{ep.dir, "epic", eid})
			fm := frontMatter(ep.md)
			var ids []string
			for _, k := range []string{"session_controller", "previous_controller"} {
				if fm[k] != "" {
					ids = append(ids, fm[k])
				}
			}
			for _, sid := range strings.Split(strings.Join(ids, ","), ",") {
				if sid != "" {
					bySession[strings.TrimFunc(sid, isPySpace)] = role{"epic", eid, "controller"}
				}
			}
		}
	}
	return bySession, byDir
}

func placeOf(cwd string, byDir []place, home string) (string, string) {
	if cwd == "" {
		return "other", ""
	}
	for _, p := range byDir {
		if cwd == p.dir || strings.HasPrefix(cwd, p.dir+string(os.PathSeparator)) {
			return p.kind, p.id
		}
	}
	if home == "" {
		return "other", cwd
	}
	return "other", strings.ReplaceAll(cwd, home, "~")
}

func usageOf(path string, cutoff float64) Usage {
	f, err := os.Open(path)
	if err != nil {
		return Usage{}
	}
	defer func() { _ = f.Close() }()
	return ReadUsage(f, cutoff)
}

func expand(p, home string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

func mtime(p string) (float64, bool) {
	fi, err := os.Stat(p)
	if err != nil {
		return 0, false
	}
	return float64(fi.ModTime().UnixNano()) / 1e9, true
}

// sessions reads every main session touched in the window, largest first.
func sessions(o Options, cutoff float64, bySession map[string]role, byDir []place) ([]Session, int64) {
	var out []Session
	var subCtx int64
	seen := map[string]bool{}
	for _, cd := range o.ClaudeDirs {
		cd = expand(cd, o.Home)
		for _, proj := range glob(filepath.Join(cd, "projects")) {
			if fi, err := os.Stat(proj); err != nil || !fi.IsDir() {
				continue
			}
			for _, f := range glob(proj) {
				if !strings.HasSuffix(f, ".jsonl") {
					continue
				}
				resolved, err := filepath.EvalSymlinks(f)
				if err != nil {
					resolved = f
				}
				if m, ok := mtime(f); seen[resolved] || !ok || m < cutoff {
					continue
				}
				seen[resolved] = true
				u := usageOf(f, cutoff)
				if u.Calls == 0 {
					continue
				}
				var subs int64
				for _, sf := range glob(filepath.Join(strings.TrimSuffix(f, ".jsonl"), "subagents")) {
					if strings.HasSuffix(sf, ".jsonl") {
						subs += usageOf(sf, cutoff).CtxSum
					}
				}
				subCtx += subs
				id := strings.TrimSuffix(filepath.Base(f), ".jsonl")
				kind, ident := placeOf(u.Cwd, byDir, o.Home)
				out = append(out, Session{ID: id, Account: filepath.Base(cd), Where: kind, Place: ident,
					Role: bySession[id].role, Cwd: u.Cwd, Usage: u, SubagentCtx: subs})
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CtxSum > out[j].CtxSum })
	return out, subCtx
}

var (
	autoBlock = regexp.MustCompile(`(?s)<!-- auto:start.*?<!-- auto:end -->`)
	fmStatus  = map[string]bool{"active": true, "ativa": true}
)

// taskStatus is a task's status from its front matter: with a "stage:" (ADR 0008) closed when it has a "closed:"
// date, done on an exit stage, active otherwise; an older note's own "status:". The same rule as memory.TaskStatus
// (stats imports nothing of ours).
func taskStatus(fm map[string]string) string {
	st, ok := fm["stage"]
	switch {
	case !ok:
		return fm["status"]
	case fm["closed"] != "":
		return "closed"
	case st == "done" || st == "discarded":
		return "done"
	}
	return "active"
}

// nextStepOwn is the agent's own lines of Next step (the block between the auto markers is written by task).
func nextStepOwn(text string) string {
	const h = "## Next step\n"
	i := strings.Index(text, h)
	for i > 0 && text[i-1] != '\n' {
		j := strings.Index(text[i+1:], h)
		if j < 0 {
			i = -1
			break
		}
		i += 1 + j
	}
	if i < 0 {
		return ""
	}
	rest := text[i+len(h):]
	if !strings.HasPrefix(rest, "## ") {
		if j := strings.Index(rest, "\n## "); j >= 0 {
			rest = rest[:j+1]
		}
	} else {
		rest = ""
	}
	return autoBlock.ReplaceAllString(rest, "")
}

func decodeFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !utf8.Valid(b) { // open(…, encoding="utf-8") raises UnicodeDecodeError, a ValueError: skipped too
		return fmt.Errorf("%s: not UTF-8", path)
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err := d.Decode(v); err != nil {
		return err
	}
	// json.load refuses anything but whitespace after the value ("Extra data"), and stats.py skips the file
	if len(bytes.TrimLeft(b[d.InputOffset():], " \t\n\r")) > 0 {
		return fmt.Errorf("%s: extra data after the JSON value", path)
	}
	return nil
}

// readText is open(path, encoding="utf-8").read(): universal newlines, \r\n and \r read as \n.
func readText(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n"), nil
}
