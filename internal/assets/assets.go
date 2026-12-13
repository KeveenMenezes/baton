// Package assets holds what baton ships besides its code: the role prompts (roles/) and the templates of the notes,
// the folders' CLAUDE.md and their .claude/settings.json (templates/), embedded in the binary. A user changes them
// without rebuilding: a file of the same name in the override folder (~/.config/baton/{roles,templates}/) replaces
// the embedded one, and <name>.local.md is appended to the Markdown ones (a line of one's own without copying the
// rest). Claude reads a role from a file, so Materialize writes the composed roles to a state folder.
//
// The embedded files: roles/ (<role>.md, and settings-200k.json, the settings of an agent without the 1M window)
// and templates/ (TASK.md, EPIC.md, the folders' CLAUDE-task.md / CLAUDE-epic.md, the .claude/settings.json of task
// and epic folders, the vault's epic-tasks.base.md). They are generic: anything of one company or person goes in
// the override folder.
//
// It reads the override folder and writes the state folder it is given; it decides neither (cli does, from the
// environment).
package assets

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed roles templates
var embedded embed.FS

// Kinds of asset: the folder under the embedded tree and under the override folder.
const (
	Roles     = "roles"
	Templates = "templates"
)

// Source says where an asset's text came from.
type Source string

// The sources: the binary, a replacing file, either one with a .local.md appended, or TASK_ROLES_DIR (doctor
// roles names it; Set never reads that folder).
const (
	Embedded      Source = "embedded"
	Override      Source = "override"
	EmbeddedLocal Source = "embedded + local"
	OverrideLocal Source = "override + local"
	RolesEnv      Source = "TASK_ROLES_DIR"
)

// Set is the assets as a user sees them: the embedded ones under the override folder Dir ("" : the embedded only).
type Set struct {
	Dir string // the override folder: <Dir>/roles/<name>, <Dir>/templates/<name>
}

// Item is one asset and where it comes from (Sources).
type Item struct {
	Kind, Name string
	Source     Source
	Path       string // the override or local file ("" for the embedded one alone)
}

// Role is a role's text: a role name ("implementer": implementer.md) or a file of the roles folder
// ("settings-200k.json").
func (s Set) Role(name string) (string, Source, error) {
	if path.Ext(name) == "" {
		name += ".md"
	}
	return s.read(Roles, name)
}

// Template is a template's text ("TASK.md", "settings.json").
func (s Set) Template(name string) (string, Source, error) { return s.read(Templates, name) }

// read composes kind/name: the override file, else the embedded one; then, for Markdown, <base>.local.md appended.
func (s Set) read(kind, name string) (string, Source, error) {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return "", "", fmt.Errorf("asset %s/%q: not a file name", kind, name)
	}
	txt, src, err := "", Embedded, error(nil)
	if b, ok, rerr := s.override(kind, name); rerr != nil {
		return "", "", rerr
	} else if ok {
		txt, src = string(b), Override
	} else {
		b, err = embedded.ReadFile(kind + "/" + name)
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", fmt.Errorf("no %s %q (embedded or in %s)", strings.TrimSuffix(kind, "s"), name, s.folder(kind))
		}
		if err != nil {
			return "", "", fmt.Errorf("read %s/%s: %w", kind, name, err)
		}
		txt = string(b)
	}
	if strings.HasSuffix(name, ".md") && !strings.HasSuffix(name, ".local.md") {
		if b, ok, rerr := s.override(kind, strings.TrimSuffix(name, ".md")+".local.md"); rerr != nil {
			return "", "", rerr
		} else if ok {
			txt = appendLocal(txt, string(b))
			if src == Embedded {
				src = EmbeddedLocal
			} else {
				src = OverrideLocal
			}
		}
	}
	return txt, src, nil
}

// appendLocal puts the local text after the base one, a blank line between them.
func appendLocal(base, local string) string {
	base = strings.TrimRight(base, "\n")
	if base == "" {
		return local
	}
	return base + "\n\n" + local
}

func (s Set) folder(kind string) string {
	if s.Dir == "" {
		return "(no override folder)"
	}
	return filepath.Join(s.Dir, kind)
}

// override reads <Dir>/<kind>/<name> (ok false when there is none).
func (s Set) override(kind, name string) ([]byte, bool, error) {
	if s.Dir == "" {
		return nil, false, nil
	}
	p := filepath.Join(s.Dir, kind, name)
	b, err := os.ReadFile(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, false, nil
	case err != nil:
		return nil, false, fmt.Errorf("read %s: %w", p, err)
	}
	return b, true, nil
}

// names lists the assets of kind: the embedded ones and the override folder's own (a new role is a file there),
// the .local.md files left out (they belong to another name).
func (s Set) names(kind string) []string {
	seen := map[string]bool{}
	ents, _ := embedded.ReadDir(kind)
	for _, e := range ents {
		seen[e.Name()] = true
	}
	if s.Dir != "" {
		ents, _ := os.ReadDir(filepath.Join(s.Dir, kind))
		for _, e := range ents {
			if n := e.Name(); e.Type().IsRegular() && !strings.HasSuffix(n, ".local.md") && !strings.HasPrefix(n, ".") {
				seen[n] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// Sources lists every role and template and where it comes from; with rolesEnv (TASK_ROLES_DIR) the roles are that
// folder's files, as the agents get them.
func (s Set) Sources(rolesEnv string) ([]Item, error) {
	var out []Item
	if rolesEnv != "" {
		ents, err := os.ReadDir(rolesEnv)
		if err != nil {
			return nil, fmt.Errorf("TASK_ROLES_DIR: %w", err)
		}
		for _, e := range ents {
			if e.Type().IsRegular() {
				out = append(out, Item{Kind: Roles, Name: e.Name(), Source: RolesEnv, Path: filepath.Join(rolesEnv, e.Name())})
			}
		}
	}
	for _, kind := range []string{Roles, Templates} {
		if kind == Roles && rolesEnv != "" {
			continue
		}
		for _, n := range s.names(kind) {
			_, src, err := s.read(kind, n)
			if err != nil {
				return nil, err
			}
			it := Item{Kind: kind, Name: n, Source: src}
			switch src {
			case Override, OverrideLocal:
				it.Path = filepath.Join(s.Dir, kind, n)
			case EmbeddedLocal:
				it.Path = filepath.Join(s.Dir, kind, strings.TrimSuffix(n, ".md")+".local.md")
			}
			out = append(out, it)
		}
	}
	return out, nil
}

// Materialize writes the composed roles (every one Sources lists) to dir and returns it: what an agent's
// --append-system-prompt-file and --settings name. A file is rewritten only when its text changed (atomically:
// a session starting meanwhile reads the old or the new one, never half of it).
func (s Set) Materialize(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("no state folder for the roles (set XDG_STATE_HOME or HOME)")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("roles folder: %w", err)
	}
	for _, n := range s.names(Roles) {
		txt, _, err := s.read(Roles, n)
		if err != nil {
			return "", err
		}
		p := filepath.Join(dir, n)
		if old, err := os.ReadFile(p); err == nil && bytes.Equal(old, []byte(txt)) {
			continue
		}
		if err := writeAtomic(p, []byte(txt)); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// StateDir is where Materialize writes the roles: $BATON_STATE_DIR/roles, else $XDG_STATE_HOME/baton/roles, else
// ~/.local/state/baton/roles ("" with no home), as agentstate.Dir names the registry.
func StateDir(getenv func(string) string) string {
	if d := getenv("BATON_STATE_DIR"); d != "" {
		return filepath.Join(d, Roles)
	}
	if d := getenv("XDG_STATE_HOME"); filepath.IsAbs(d) {
		return filepath.Join(d, "baton", Roles)
	}
	if h := getenv("HOME"); filepath.IsAbs(h) {
		return filepath.Join(h, ".local", "state", "baton", Roles)
	}
	return ""
}

// Render replaces every {{KEY}} of a template with its value. Ported from render (dotfiles task/epic.sh).
func Render(t string, kv map[string]string) string {
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		t = strings.ReplaceAll(t, "{{"+k+"}}", kv[k])
	}
	return t
}

func writeAtomic(p string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(p), "."+filepath.Base(p)+".")
	if err != nil {
		return fmt.Errorf("write %s: %w", p, err)
	}
	_, werr := tmp.Write(data)
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o644)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), p)
	}
	if werr != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write %s: %w", p, werr)
	}
	return nil
}
