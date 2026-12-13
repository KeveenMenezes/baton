package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/model"
)

// TestRealRoundTrip reads and rewrites the .task files of every task under BATON_REAL_ROOTS (copies, in a temp
// folder): after a no-op update each file means what it meant before, older stage and status names in today's
// words. Skipped without BATON_REAL_ROOTS (the notes of a real machine).
//
//	BATON_REAL_ROOTS=~/Documents/wiipo/tasks:~/Documents/personal/tasks go test ./internal/store -run Real -v
func TestRealRoundTrip(t *testing.T) {
	roots := os.Getenv("BATON_REAL_ROOTS")
	if roots == "" {
		t.Skip("BATON_REAL_ROOTS not set")
	}
	src := New(filepath.SplitList(roots))
	n := 0
	for _, r := range src.Tasks() {
		files, _ := filepath.Glob(filepath.Join(r.Dir, ".task", "*.json"))
		if len(files) == 0 {
			continue
		}
		dir := filepath.Join(t.TempDir(), r.ID)
		_ = os.MkdirAll(filepath.Join(dir, ".task"), 0o755)
		before := map[string]any{}
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(dir, ".task", filepath.Base(f)), b, 0o644)
			var v any
			if json.Unmarshal(b, &v) == nil {
				before[filepath.Base(f)] = v
			}
		}
		s := New([]string{filepath.Dir(dir)})
		if _, ok := before[StateFile]; ok {
			if _, err := s.UpdateState(dir, func(st model.State) (model.State, []string, error) {
				return cycle.NormalizeState(st), nil, nil
			}); err != nil {
				t.Errorf("%s state: %v", r.ID, err)
			}
		}
		if _, ok := before[AcceptanceFile]; ok {
			if _, err := s.UpdateAcceptance(dir, func(c []model.Criterion) ([]model.Criterion, error) { return c, nil }); err != nil {
				t.Errorf("%s acceptance: %v", r.ID, err)
			}
		}
		if _, ok := before[ReviewFile]; ok {
			if _, err := s.UpdateReview(dir, func(f []model.Finding) ([]model.Finding, error) { return f, nil }); err != nil {
				t.Errorf("%s review: %v", r.ID, err)
			}
		}
		if _, ok := before[MapFile]; ok {
			if _, err := s.UpdateMap(dir, func(m cycle.Map) (cycle.Map, bool, error) { return m, true, nil }); err != nil {
				t.Errorf("%s map: %v", r.ID, err)
			}
		}
		for name, want := range before {
			b, _ := os.ReadFile(filepath.Join(dir, ".task", name))
			var got any
			if err := json.Unmarshal(b, &got); err != nil {
				t.Errorf("%s/%s: not JSON after the rewrite: %v", r.ID, name, err)
				continue
			}
			want = today(name, want)
			if !reflect.DeepEqual(got, want) {
				g, _ := json.Marshal(got)
				w, _ := json.Marshal(want)
				t.Errorf("%s/%s changed:\n got %s\nwant %s", r.ID, name, g, w)
			}
		}
		n++
	}
	t.Logf("%d tasks with .task files read and rewritten", n)
}

// today is what a file means in today's words: older stage names (state.json) and node statuses (map.json, a missing
// one is planned), as the bash state_read and map.py's load give them; the state also gets what the bash state_apply
// always writes (stage_log, rounds).
func today(name string, v any) any {
	switch name {
	case StateFile:
		o, ok := v.(map[string]any)
		if !ok {
			return v
		}
		norm := func(m map[string]any, k string) {
			if s, ok := m[k].(string); ok {
				m[k] = string(cycle.Normalize(s))
			}
		}
		norm(o, "stage")
		if log, ok := o["stage_log"].([]any); ok {
			for _, x := range log {
				if m, ok := x.(map[string]any); ok {
					norm(m, "stage")
					norm(m, "from")
				}
			}
		}
		if r, ok := o["ready"].(map[string]any); ok {
			norm(r, "next")
			norm(r, "from")
		}
	case MapFile:
		o, ok := v.(map[string]any)
		if !ok {
			return v
		}
		if nodes, ok := o["nodes"].([]any); ok {
			for _, x := range nodes {
				if m, ok := x.(map[string]any); ok {
					s, _ := m["status"].(string)
					if strings.TrimSpace(s) == "" {
						s = "planned"
					}
					m["status"] = cycle.NormStatus(s)
				}
			}
		}
	}
	return v
}
