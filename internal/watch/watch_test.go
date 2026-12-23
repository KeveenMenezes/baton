package watch

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/mux/fake"
	"github.com/KeveenMenezes/baton/internal/store"
)

type steps struct {
	mu       sync.Mutex
	syncErr  error
	autopark string
	ticks    []string
	syncs    int
	parks    int
	notices  []Notice
}

func (s *steps) Settle(context.Context) []Notice { return s.notices }

func (s *steps) EpicSync(context.Context) error {
	s.mu.Lock()
	s.syncs++
	s.mu.Unlock()
	return s.syncErr
}
func (s *steps) Autopark(context.Context) (string, error) {
	s.mu.Lock()
	s.parks++
	s.mu.Unlock()
	return s.autopark, nil
}
func (s *steps) CycleTick(_ context.Context, id string, sync bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sync {
		id += " --sync"
	}
	s.ticks = append(s.ticks, id)
	return nil
}

var t0 = time.Date(2026, 12, 13, 10, 0, 0, 0, time.Local)

func task(t *testing.T, root, id, stage, status string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	_ = os.MkdirAll(filepath.Join(dir, ".task"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "TASK.md"), []byte("---\nstatus: "+status+"\n---\n# "+id+"\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".task", "state.json"), []byte(`{"stage":"`+stage+`"}`), 0o644)
	return dir
}

func setup(t *testing.T) (*Watcher, *fake.Mux, *steps, *bytes.Buffer, string) {
	home := t.TempDir()
	root := filepath.Join(home, "notes")
	_ = os.MkdirAll(root, 0o755)
	m := &fake.Mux{}
	s := &steps{}
	var out bytes.Buffer
	now := t0
	w := &Watcher{
		Env: config.Watch{SyncEvery: 900, AutoparkEvery: 900, PRTTL: 300, Cache: filepath.Join(home, ".cache", "task"), Home: home},
		Mux: m, Store: store.New([]string{root}), Steps: s, Notify: true,
		Now: func() time.Time { return now }, Out: &out,
	}
	return w, m, s, &out, root
}

func lines(b *bytes.Buffer) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		if l != "" {
			out = append(out, strings.TrimPrefix(l, "2026-12-13 10:00:00 "))
		}
	}
	return out
}

// Ported from the watch cases of tests/unit.sh (dotfiles): the stamps, the home guard, autopark and blocked.
func TestTickStampsAndSync(t *testing.T) {
	w, _, s, out, _ := setup(t)
	s.autopark = "\x1b[1mparked\x1b[0m t1 (idle 3h)\nsomething else\nkept t2 (open PR)\n"
	w.Tick(context.Background())
	want := []string{"epic sync: done", "autopark: parked t1 (idle 3h)", "kept t2 (open PR)"}
	if got := lines(out); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("first tick:\n got %q\nwant %q", got, want)
	}
	out.Reset()
	w.Tick(context.Background()) // stamps fresh: nothing
	if out.Len() != 0 || s.syncs != 1 || s.parks != 1 {
		t.Errorf("second tick ran again: %q syncs=%d parks=%d", out.String(), s.syncs, s.parks)
	}
	w.Now = func() time.Time { return t0.Add(16 * time.Minute) }
	s.syncErr = errors.New("\x1b[31m→ syncing t1\x1b[0m\nerror: az login expired\n→ t2")
	s.autopark = ""
	w.Tick(context.Background())
	got := strings.Join(lines(out), "|")
	if !strings.Contains(got, "epic sync: failed (error: az login expired)") || !strings.Contains(got, "autopark: nothing to park") {
		t.Errorf("third tick: %q", got)
	}
}

func TestHerdrDownSkipsAutoparkAndBlocked(t *testing.T) {
	w, m, s, out, _ := setup(t)
	m.Fail = map[string]error{"Snapshot": errors.New("down")}
	if w.Up(context.Background()) {
		t.Error("up")
	}
	w.Tick(context.Background())
	if s.parks != 0 || strings.Contains(out.String(), "autopark") {
		t.Errorf("autopark ran without herdr: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(w.Env.Cache, "autopark.stamp")); err == nil {
		t.Error("autopark stamp touched without herdr")
	}
}

func TestBlockedOncePerBlock(t *testing.T) {
	w, m, _, out, root := setup(t)
	w.Env.SyncEvery, w.Env.AutoparkEvery = 1<<30, 1<<30
	_ = os.MkdirAll(w.Env.Cache, 0o755)
	_ = os.WriteFile(filepath.Join(w.Env.Cache, "sync.stamp"), nil, 0o644)
	_ = os.WriteFile(filepath.Join(w.Env.Cache, "autopark.stamp"), nil, 0o644)
	_ = os.Chtimes(filepath.Join(w.Env.Cache, "sync.stamp"), t0, t0)
	_ = os.Chtimes(filepath.Join(w.Env.Cache, "autopark.stamp"), t0, t0)
	m.Agents = []mux.Agent{
		{PaneID: "p1", Name: "t1-impl", Status: "blocked", Cwd: filepath.Join(root, "t1", "baton")},
		{PaneID: "p2", Status: "blocked", Cwd: filepath.Join(root, "t2")},
		{PaneID: "p3", Name: "elsewhere", Status: "blocked", Cwd: "/tmp/x"},
		{PaneID: "p4", Name: "t3-impl", Status: "working", Cwd: filepath.Join(root, "t3")},
		{PaneID: "p5", Name: "prefix", Status: "blocked", Cwd: root + "-other/t1"},
	}
	w.Tick(context.Background())
	got := lines(out)
	sort.Strings(got)
	want := []string{"blocked: p2 (notes/t2)", "blocked: t1-impl (notes/t1/baton)"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q want %q", got, want)
	}
	if !m.Has("notify t1-impl blocked | notes/t1/baton — it waits on you | request") {
		t.Errorf("calls %q", m.Calls)
	}
	out.Reset()
	w.Tick(context.Background())
	if out.Len() != 0 {
		t.Errorf("notified twice: %q", out.String())
	}
	m.Agents[0].Status = "working" // unblocks, then blocks again: a new notification
	w.Tick(context.Background())
	m.Agents[0].Status = "blocked"
	w.Notify = false
	m.Calls = nil
	w.Tick(context.Background())
	if got := lines(out); len(got) != 1 || got[0] != "blocked: t1-impl (notes/t1/baton)" || len(m.Calls) != 0 {
		t.Errorf("block again: %q calls %q", got, m.Calls)
	}
}

func TestShipTick(t *testing.T) {
	w, m, s, out, root := setup(t)
	m.Fail = map[string]error{"Snapshot": errors.New("down")}
	stale := task(t, root, "t1", "ship", "active")
	fresh := task(t, root, "t2", "ship", "ativa")
	_ = os.WriteFile(filepath.Join(fresh, ".task", "pr.json"), []byte("{}"), 0o644)
	_ = os.Chtimes(filepath.Join(fresh, ".task", "pr.json"), t0, t0)
	posted := task(t, root, "t3", "ship", "active")
	_ = os.WriteFile(filepath.Join(posted, ".task", "pr.json"), []byte("{}"), 0o644)
	_ = os.Chtimes(filepath.Join(posted, ".task", "pr.json"), t0, t0)
	_ = os.WriteFile(filepath.Join(posted, ".task", "pr-posted.json"), []byte(`{"at":1}`), 0o644)
	locked := task(t, root, "t4", "ship", "active")
	_ = os.Mkdir(filepath.Join(locked, ".task", "pr.sync.lock"), 0o755)
	_ = os.Chtimes(filepath.Join(locked, ".task", "pr.sync.lock"), t0, t0)
	task(t, root, "t5", "build", "active")
	task(t, root, "t6", "ship", "done")
	w.Tick(context.Background())
	sort.Strings(s.ticks)
	if strings.Join(s.ticks, "|") != "t1 --sync|t3" {
		t.Errorf("ticks %q", s.ticks)
	}
	if got := lines(out); got[len(got)-1] != "ship: 4 task(s) checked (PR state, nudge)" {
		t.Errorf("log %q", got)
	}
	// the same tasks: nothing said; one more, one less: said once
	out.Reset()
	w.Tick(context.Background())
	t7 := task(t, root, "t7", "ship", "active")
	w.Tick(context.Background())
	w.Tick(context.Background())
	_ = os.WriteFile(filepath.Join(t7, ".task", "state.json"), []byte(`{"stage":"build"}`), 0o644)
	w.Tick(context.Background())
	var ship []string
	for _, l := range lines(out) {
		if strings.HasPrefix(l, "ship:") {
			ship = append(ship, l)
		}
	}
	if strings.Join(ship, "|") != "ship: 5 task(s) checked (PR state, nudge)|ship: 4 task(s) checked (PR state, nudge)" {
		t.Errorf("ship lines %q", ship)
	}
	if _, err := os.Stat(filepath.Join(stale, ".task", "pr.sync.lock")); err == nil {
		t.Error("lock left behind")
	}
	if _, err := os.Stat(filepath.Join(locked, ".task", "pr.sync.lock")); err != nil {
		t.Error("someone else's fresh lock removed")
	}
}

func TestLoopOnceSaysHerdrDown(t *testing.T) {
	w, m, _, out, _ := setup(t)
	m.Fail = map[string]error{"Snapshot": errors.New("down")}
	w.Loop(context.Background(), time.Minute, true)
	if !strings.HasPrefix(lines(out)[0], "herdr is not running: autopark and the blocked-agent notifications wait for it") {
		t.Errorf("%q", out.String())
	}
}
