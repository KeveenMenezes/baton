package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
)

// jq is jq -c's output: one line, no spaces.
func (v *jv) jq() string {
	switch v.kind {
	case 'o':
		parts := make([]string, len(v.vals))
		for i, x := range v.vals {
			parts[i] = quote(v.keys[i]) + ":" + x.jq()
		}
		return "{" + strings.Join(parts, ",") + "}"
	case 'a':
		parts := make([]string, len(v.vals))
		for i, x := range v.vals {
			parts[i] = x.jq()
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	return v.raw
}

// en is the bash `opt_en` on one key of an object: an older stage name becomes today's; a missing key becomes null.
func en(o *jv, k string) {
	x := o.get(k)
	if x == nil {
		o.set(k, jnull)
		return
	}
	var s string
	if x.kind == 's' && strings.HasPrefix(x.raw, `"`) && json.Unmarshal([]byte(x.raw), &s) == nil {
		o.set(k, jstr(string(cycle.Normalize(s))))
	}
}

// StateJSON is `task stage <id> --json`: the whole state file as the bash state_read gives it (older stage names
// in today's words, unknown keys kept), compact, with the task id first.
// Ported from state_read + CYCLE_EN_JQ (dotfiles task/cycle.sh).
func (s *Store) StateJSON(dir, id string) (string, error) {
	v, err := read(Path(dir, StateFile), freshState)
	if err != nil {
		return "", err
	}
	if v.kind != 'o' {
		return "", fmt.Errorf("%s: not an object", Path(dir, StateFile))
	}
	if n := NoteIn(dir); n != "" { // the stage is the note's (ADR 0008), first as the bash state_read puts it
		if txt, err := ReadNote(n); err == nil {
			var raw string
			if x := v.get("stage"); x != nil && x.kind == 's' {
				_ = json.Unmarshal([]byte(x.raw), &raw)
			}
			if v.get("stage") == nil {
				v.keys, v.vals = append([]string{"stage"}, v.keys...), append([]*jv{jnull}, v.vals...)
			}
			v.set("stage", jstrOrNull(memory.TaskStage(txt, raw)))
		}
	}
	en(v, "stage")
	sl := v.get("stage_log")
	if sl == nil || sl.kind != 'a' {
		sl = &jv{kind: 'a'}
		v.set("stage_log", sl)
	}
	for _, t := range sl.vals {
		if t.kind == 'o' {
			en(t, "stage")
			en(t, "from")
		}
	}
	if r := v.get("ready"); r == nil {
		v.set("ready", jnull)
	} else if r.kind == 'o' {
		en(r, "next")
		en(r, "from")
	}
	out := object().set("id", jstr(id))
	out.keys, out.vals = append(out.keys, v.keys...), append(out.vals, v.vals...)
	return out.jq(), nil
}

// Raw is a .task file as it is on disk, or empty (followed by a newline) when it has none: `list --json`.
func Raw(dir, name, empty string) ([]byte, error) {
	b, err := os.ReadFile(Path(dir, name))
	if err == nil && len(b) > 0 {
		return b, nil
	}
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", Path(dir, name), err)
	}
	return []byte(empty + "\n"), nil
}

// EnsureList creates an empty list file ("[]") when the task has none, as `task review-finding` does on any call.
func EnsureList(dir, name string) error {
	p := Path(dir, name)
	if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return fmt.Errorf("mkdir %s: %w", filepath.Dir(p), err)
	}
	if err := os.WriteFile(p, []byte("[]\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	return nil
}

// AppendEffects appends a transition's effects to path, one JSON array a line (the task id, the kind, its arguments):
// what the tests record (BATON_EFFECTS); the bash task ran them until it was retired (ADR 0004, 0012). Nothing
// happens when path is empty.
func AppendEffects(path, id string, effs []cycle.Effect) error {
	if path == "" || len(effs) == 0 {
		return nil
	}
	var b strings.Builder
	for _, e := range effs {
		b.WriteString(jstrs(append([]string{id}, e...)).jq())
		b.WriteByte('\n')
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("effects %s: %w", path, err)
	}
	_, err = f.WriteString(b.String())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("effects %s: %w", path, err)
	}
	return nil
}
