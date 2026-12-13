package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"testing"
)

// Many baton processes writing one task at once, through the lock files (ported from baton-concurrency.sh, which
// raced baton against the bash; with the bash gone the race is baton against baton, process against process: the
// store's goroutine tests do not cross a process boundary).
func TestConcurrentWriters(t *testing.T) {
	const n = 30
	w := newWorld(t)
	w.env["TASK_LOG_KEEP"] = "10"
	dir := filepath.Join(w.Root, "t1")
	w.copyFixture("t1", dir)

	race := func(args func(i int) []string) []string {
		var mu sync.Mutex
		var errs []string
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				a := args(i)
				if r := w.baton(w.Root, nil, a...); r.Code != 0 || strings.Contains(r.Err, "rror") {
					mu.Lock()
					errs = append(errs, fmt.Sprintf("task %s: %d %s", strings.Join(a, " "), r.Code, r.Err))
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		return errs
	}

	t.Run("log", func(t *testing.T) {
		if errs := race(func(i int) []string { return []string{"log", "t1", fmt.Sprintf("entry %d", i)} }); len(errs) > 0 {
			t.Fatalf("writers failed:\n%s", strings.Join(errs, "\n"))
		}
		var all string
		for _, f := range []string{"TASK.md", "LOG.md"} {
			b, _ := os.ReadFile(filepath.Join(dir, f))
			all += string(b)
		}
		got := regexp.MustCompile(`(?m)entry \d+$`).FindAllString(all, -1)
		sort.Strings(got)
		seen := map[string]bool{}
		for _, e := range got {
			if seen[e] {
				t.Errorf("%s twice", e)
			}
			seen[e] = true
		}
		if len(seen) != n {
			t.Errorf("%d entries of %d", len(seen), n)
		}
		note, _ := os.ReadFile(filepath.Join(dir, "TASK.md"))
		_, logSec, _ := strings.Cut(string(note), "## Log")
		if k := len(regexp.MustCompile(`(?m)^- \d{4}-`).FindAllString(logSec, -1)); k != 10 {
			t.Errorf("the Log keeps %d entries, want TASK_LOG_KEEP=10", k)
		}
	})

	t.Run("stage", func(t *testing.T) {
		stages := []string{"build", "check", "ship"}
		if errs := race(func(i int) []string { return []string{"stage", "t1", stages[i%3]} }); len(errs) > 0 {
			t.Fatalf("writers failed:\n%s", strings.Join(errs, "\n"))
		}
		var st struct {
			Log []map[string]any `json:"stage_log"`
		}
		b, err := os.ReadFile(filepath.Join(dir, ".task", "state.json"))
		must(t, err)
		if err := json.Unmarshal(b, &st); err != nil {
			t.Fatalf("state.json is not JSON: %v\n%s", err, b)
		}
		// a stage set to the one it has is no change: at most n entries, at least one per distinct stage
		if len(st.Log) == 0 || len(st.Log) > n {
			t.Errorf("stage_log has %d entries for %d writers", len(st.Log), n)
		}
	})

	t.Run("accept and map", func(t *testing.T) {
		errs := race(func(i int) []string {
			if i%2 == 0 {
				return []string{"accept", "t1", "add", fmt.Sprintf("criterion %d", i)}
			}
			return []string{"map", "t1", "add-node", fmt.Sprintf("n%d", i), "service", fmt.Sprintf("Node %d", i)}
		})
		if len(errs) > 0 {
			t.Fatalf("writers failed:\n%s", strings.Join(errs, "\n"))
		}
		var acc []map[string]any
		b, err := os.ReadFile(filepath.Join(dir, ".task", "acceptance.json"))
		must(t, err)
		if err := json.Unmarshal(b, &acc); err != nil || len(acc) != n/2 {
			t.Errorf("acceptance.json: %d criteria of %d (%v)", len(acc), n/2, err)
		}
		ids := map[any]bool{}
		for _, a := range acc {
			ids[a["id"]] = true
		}
		if len(ids) != len(acc) {
			t.Errorf("two criteria share an id: %s", b)
		}
		var m struct {
			Nodes []map[string]any `json:"nodes"`
		}
		b, err = os.ReadFile(filepath.Join(dir, ".task", "map.json"))
		must(t, err)
		if err := json.Unmarshal(b, &m); err != nil || len(m.Nodes) != n/2 {
			t.Errorf("map.json: %d nodes of %d (%v)", len(m.Nodes), n/2, err)
		}
	})
}
