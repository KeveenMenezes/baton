package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// What Claude Code's hooks read and write (baton hook session-start | post-tool | stop): the note of a session's
// folder with no config, the epic's note beside it, the last automatic Log line per kind and the once-per-stage
// markers.

// pointerRx is the line of a code folder's CLAUDE.md that names its vault note (VaultPointer).
var pointerRx = regexp.MustCompile("^The note is `(.*)` \\(in the notes vault")

// hookNoteAt is the note of folder d at that level: the vault note its CLAUDE.md names (it wins when both layouts
// exist), else its TASK.md, else its EPIC.md; "" when none. Ported from hook_note_at (dotfiles task/hooks/note.sh).
func hookNoteAt(d string) string {
	if b, err := os.ReadFile(filepath.Join(d, "CLAUDE.md")); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if m := pointerRx.FindStringSubmatch(l); m != nil {
				if filepath.Base(m[1]) == filepath.Base(d)+".md" && isFile(m[1]) {
					return m[1]
				}
				break
			}
		}
	}
	for _, n := range []string{"TASK.md", "EPIC.md"} {
		if p := filepath.Join(d, n); isFile(p) {
			return p
		}
	}
	return ""
}

// HookNote finds the note of a session's folder with no config, in either layout: the note of the nearest folder at
// or above folder that has one, else (the agent cd'd into the vault note's folder) the one of the session's project
// folder project (CLAUDE_PROJECT_DIR). It returns the note and the folder it was found from ("" when none).
// A bare <X>/<X>.md is never taken for a note: only a CLAUDE.md names a vault one.
// Ported from hook_note (dotfiles task/hooks/note.sh).
func HookNote(folder, project string) (note, code string) {
	for d := folder; d != "/" && d != "" && d != "."; d = filepath.Dir(d) {
		if n := hookNoteAt(d); n != "" {
			return n, d
		}
	}
	if project != "" && project != folder {
		if n := hookNoteAt(project); n != "" {
			return n, project
		}
	}
	return "", ""
}

// HookIsEpic says whether a note HookNote found is an epic's: EPIC.md, or a note under <vault>/epics/.
// Ported from hook_is_epic (dotfiles task/hooks/note.sh).
func HookIsEpic(note string) bool {
	return filepath.Base(note) == "EPIC.md" || filepath.Base(filepath.Dir(filepath.Dir(note))) == "epics"
}

// HookEpicNote is the note of the epic of a task whose note HookNote found from code: the task's vault first
// (<vault>/epics/<epic>/<epic>.md), then <root>/_epics/<epic> beside the code folder ("" when none).
// Ported from hook_epic_note (dotfiles task/hooks/note.sh).
func HookEpicNote(epic, note, code string) string {
	if epic == "" || strings.ContainsAny(epic, `/\`) {
		return ""
	}
	if filepath.Base(note) != "TASK.md" {
		v := filepath.Dir(filepath.Dir(filepath.Dir(note)))
		if p := VaultEpic(v, epic); isFile(p) {
			return p
		}
	} else if code == "" {
		code = filepath.Dir(note)
	}
	if code == "" {
		return ""
	}
	d := filepath.Join(filepath.Dir(code), "_epics", epic)
	if fi, err := os.Stat(d); err != nil || !fi.IsDir() {
		return ""
	}
	return hookNoteAt(d)
}

// AutologFile keeps the last automatic Log line per kind (push, pr, test) of a task.
const AutologFile = "autolog.json"

// LogOnce writes text to the note's Log unless it is the last line written for kind (the same push or green run
// seen twice); it says whether it wrote. dir is the note's folder (.task/ is there). Ported from log_once
// (dotfiles task/hooks/post-tool.sh).
func (s *Store) LogOnce(dir, note, kind, text string, at time.Time, keep int) (bool, error) {
	p := Path(dir, AutologFile)
	unlock, err := s.lock(p)
	if err != nil {
		return false, err
	}
	defer unlock()
	last := map[string]any{}
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &last) // an unreadable file starts over, as the bash's jq || jq -n
	}
	if v, ok := last[kind].(string); ok && v == text {
		return false, nil
	}
	if err := s.Log(note, text, at, keep); err != nil {
		return false, err
	}
	last[kind] = text
	b, err := json.MarshalIndent(last, "", "  ")
	if err != nil {
		return true, err
	}
	return true, writeAtomic(p, append(b, '\n'), ".autolog.")
}

// Mark creates the marker file name in the task's .task/ (dir: the note's folder) and says whether it was not there
// yet: the Stop hook's once-per-stage reminder (reminded-<stage>-r<round>) and its config warning.
func Mark(dir, name string) (bool, error) {
	f, err := os.OpenFile(Path(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

// Marked reports whether the marker is there.
func Marked(dir, name string) bool {
	_, err := os.Stat(Path(dir, name))
	return err == nil
}

// Unmark removes a marker (none is fine).
func Unmark(dir, name string) error {
	if err := os.Remove(Path(dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// The Stop hook's memory of a stage and round, in the task's .task/: reminded-<key> once the agent was reminded (or
// ran task ready), next-<key> Next step's first line when the stage started, and stage-moved, the session that
// moved the stage and where to, until that session stops.
const (
	reminded   = "reminded-"
	nextAt     = "next-"
	stageMoved = "stage-moved"
)

// StageKey names a stage and round in those files.
func StageKey(stage string, round int) string {
	if stage == "" {
		stage = "none"
	}
	return fmt.Sprintf("%s-r%d", stage, round)
}

// Remind says whether the agent is still to be reminded in this stage and round, and records it.
func Remind(dir, key string) (bool, error) { return Mark(dir, reminded+key) }

// StageStarted keeps line, Next step's first line as the stage starts; again: over the one already kept.
func StageStarted(dir, key, line string, again bool) error {
	p := Path(dir, nextAt+key)
	if !again {
		if _, err := os.Stat(p); err == nil {
			return nil
		}
	}
	return writeAtomic(p, []byte(line+"\n"), ".next.")
}

// NextChanged says whether line is not the one kept when the stage started (false when none was kept).
func NextChanged(dir, key, line string) bool {
	b, err := os.ReadFile(Path(dir, nextAt+key))
	return err == nil && strings.TrimSuffix(string(b), "\n") != line
}

// ReadyRan records a task ready that ran in stage and round from and left the task in to: no reminder for from and,
// when it moved the stage, none at the next stop of session, the agent that ran it (the new stage's own agent keeps
// its reminder). With no session (the user's shell) there is no such stop to expect.
func ReadyRan(dir, from, to, session string) error {
	if _, err := Mark(dir, reminded+from); err != nil {
		return err
	}
	if from == to || session == "" {
		return nil
	}
	return writeAtomic(Path(dir, stageMoved), []byte(session+" "+to+"\n"), ".moved.")
}

// TakeMoved says, once, whether session, which is stopping, is the one that moved the task to stage and round key.
// Another session's stop leaves the record for the one it names; one of a stage already left is dropped.
func TakeMoved(dir, session, key string) bool {
	p := Path(dir, stageMoved)
	b, err := os.ReadFile(p)
	if err != nil || session == "" {
		return false
	}
	by, to, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	return by == session && os.Remove(p) == nil && to == key
}
