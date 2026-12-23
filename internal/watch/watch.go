// Package watch is `baton watch`: the daemon that, every minute, syncs the epics, parks idle tasks, tells the user
// about agents that turned blocked, checks the PRs of the tasks in ship and settles what waits on nobody. Ported from task watch (dotfiles
// task/watch.sh): the same stamps and files in ~/.cache/task and the same log lines. The steps that act on the
// tasks (epic sync, autopark, the PR sync and nudge) come through the Steps port.
package watch

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KeveenMenezes/baton/internal/config"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/mux"
	"github.com/KeveenMenezes/baton/internal/store"
)

// Steps are the parts of a tick that act on the tasks (the cli runs them in this binary; tests fake them).
type Steps interface {
	// EpicSync runs `epic sync --all` without autopark; on failure the error carries the command's stderr.
	EpicSync(ctx context.Context) error
	// Autopark runs `autopark` and returns what it printed.
	Autopark(ctx context.Context) (string, error)
	// CycleTick refreshes the task's PR state (sync true) and drafts a nudge when one is due.
	CycleTick(ctx context.Context, id string, sync bool) error
	// Settle moves the tasks that wait on nobody (a merged ship, a tester the preflight held, a pending review, a
	// close) and returns what the user should know.
	Settle(ctx context.Context) []Notice
}

// Notice is something to tell the user: once while its Key keeps coming back, every time without one.
type Notice struct{ Key, Title, Body string }

// Watcher runs the ticks.
type Watcher struct {
	Env   config.Watch
	Mux   mux.Mux
	Store *store.Store
	Steps Steps
	// Notify is TASK_NOTIFY == 1.
	Notify bool
	Now    func() time.Time
	Out    io.Writer

	inShip string // the tasks in ship at the last tick
}

func (w *Watcher) say(format string, a ...any) {
	fmt.Fprintf(w.Out, "%s %s\n", w.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, a...))
}

// due says whether the stamp is older than every seconds (or missing), and then touches it.
// Ported from watch_due (dotfiles task/watch.sh).
func (w *Watcher) due(name string, every int) bool {
	f := filepath.Join(w.Env.Cache, name)
	if fi, err := os.Stat(f); err == nil && w.Now().Sub(fi.ModTime()) < time.Duration(every)*time.Second {
		return false
	}
	_ = os.MkdirAll(w.Env.Cache, 0o755)
	_ = os.WriteFile(f, nil, 0o644)
	now := w.Now()
	_ = os.Chtimes(f, now, now)
	return true
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

// Up says whether the multiplexer answers.
func (w *Watcher) Up(ctx context.Context) bool {
	_, err := w.Mux.Snapshot(ctx)
	return err == nil
}

// Tick runs one round. Ported from watch_tick (dotfiles task/watch.sh).
func (w *Watcher) Tick(ctx context.Context) {
	if w.due("sync.stamp", w.Env.SyncEvery) {
		if err := w.Steps.EpicSync(ctx); err != nil {
			w.say("epic sync: failed (%s)", lastLine(err.Error()))
		} else {
			w.say("epic sync: done")
		}
	}
	if snap, err := w.Mux.Snapshot(ctx); err == nil {
		if w.due("autopark.stamp", w.Env.AutoparkEvery) {
			out, _ := w.Steps.Autopark(ctx)
			var kept []string
			for _, l := range strings.Split(ansi.ReplaceAllString(out, ""), "\n") {
				if strings.Contains(l, "parked") || strings.Contains(l, "kept") {
					kept = append(kept, l)
				}
			}
			if len(kept) == 0 {
				w.say("autopark: nothing to park")
			} else {
				w.say("autopark: %s", strings.Join(kept, "\n"))
			}
		}
		w.blocked(ctx, snap)
	}
	ids := w.ship(ctx)
	sort.Strings(ids)
	if now := strings.Join(ids, " "); now != w.inShip { // said on a change: a line a minute buries the rest of the log
		w.inShip = now
		w.say("ship: %d task(s) checked (PR state, nudge)", len(ids))
	}
	w.settle(ctx)
}

// settle runs the Settle step and notifies: a notice with a key once, and again only after it was gone.
func (w *Watcher) settle(ctx context.Context) {
	f := filepath.Join(w.Env.Cache, "watch-waits.json")
	var before []string
	if b, err := os.ReadFile(f); err == nil {
		_ = json.Unmarshal(b, &before)
	}
	now := []string{}
	for _, n := range w.Steps.Settle(ctx) {
		if n.Key != "" {
			if slices.Contains(before, n.Key) {
				now = append(now, n.Key)
				continue
			}
		}
		var err error
		if w.Notify {
			err = w.Mux.Notify(ctx, n.Title, n.Body, "request")
		}
		if n.Key != "" && err == nil { // one that did not get out (the multiplexer is down) is told on a later tick
			now = append(now, n.Key)
		}
		w.say("%s (%s)", n.Title, n.Body)
	}
	b, _ := json.Marshal(now)
	_ = os.MkdirAll(w.Env.Cache, 0o755)
	_ = os.WriteFile(f, append(b, '\n'), 0o644)
}

// lastLine is the error's last line without colours, skipping the progress lines (→).
func lastLine(s string) string {
	last := ""
	for _, l := range strings.Split(ansi.ReplaceAllString(s, ""), "\n") {
		if l != "" && !strings.Contains(l, "→") {
			last = l
		}
	}
	return last
}

type blockedAgent struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// blocked notifies once per agent that turned blocked in a task or epic folder (again only after it unblocks).
// Ported from watch_blocked (dotfiles task/watch.sh).
func (w *Watcher) blocked(ctx context.Context, snap mux.Snapshot) {
	now := []blockedAgent{}
	for _, a := range snap.Agents {
		if a.Status != "blocked" || !w.underRoot(a.Cwd) {
			continue
		}
		name := a.Name
		if name == "" {
			name = a.PaneID
		}
		now = append(now, blockedAgent{Key: a.PaneID + " " + a.Name, Name: name, Dir: a.Cwd})
	}
	f := filepath.Join(w.Env.Cache, "watch-blocked.json")
	var before []blockedAgent
	if b, err := os.ReadFile(f); err == nil {
		_ = json.Unmarshal(b, &before)
	}
	seen := map[string]bool{}
	for _, b := range before {
		seen[b.Key] = true
	}
	for _, a := range now {
		if seen[a.Key] {
			continue
		}
		dir := strings.TrimPrefix(a.Dir, w.Env.Home+"/")
		if w.Notify {
			_ = w.Mux.Notify(ctx, a.Name+" blocked", dir+" — it waits on you", "request")
		}
		w.say("blocked: %s (%s)", a.Name, dir)
	}
	b, _ := json.Marshal(now)
	_ = os.MkdirAll(w.Env.Cache, 0o755)
	_ = os.WriteFile(f, append(b, '\n'), 0o644)
}

func (w *Watcher) underRoot(dir string) bool {
	for _, r := range w.Store.Roots {
		if r != "" && strings.HasPrefix(dir, r+"/") {
			return true
		}
	}
	return false
}

// ship checks every active task in ship: its PR state when .task/pr.json is TASK_PR_CACHE_TTL old (one sync at a
// time, under .task/pr.sync.lock) and a nudge when one could be due. It returns the ones in ship.
// Ported from the ship loop of watch_tick and cycle_tick (dotfiles task/watch.sh, task/cycle.sh).
func (w *Watcher) ship(ctx context.Context) []string {
	var wg sync.WaitGroup
	var ids []string
	for _, r := range w.Store.Tasks() {
		st, err := w.Store.State(r.NoteDir)
		if err != nil || st.Stage != model.StageShip || !active(r.Note) {
			continue
		}
		ids = append(ids, r.ID)
		sync := false
		var unlock func()
		if store.PRSyncDue(r.NoteDir, time.Duration(w.Env.PRTTL)*time.Second, w.Now()) {
			unlock, sync = store.LockPRSync(r.NoteDir, w.Now())
		}
		if !sync && !store.NudgePending(r.NoteDir) {
			continue
		}
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_ = w.Steps.CycleTick(ctx, id, sync)
			if unlock != nil {
				unlock()
			}
		}(r.ID)
	}
	wg.Wait()
	return ids
}

func active(note string) bool {
	txt, err := store.ReadNote(note)
	if err != nil {
		return false
	}
	return memory.OpenTask(txt)
}

// Loop ticks every interval until ctx ends (once: a single tick). Ported from cmd_watch (dotfiles task/watch.sh).
func (w *Watcher) Loop(ctx context.Context, interval time.Duration, once bool) {
	if !w.Up(ctx) {
		w.say("herdr is not running: autopark and the blocked-agent notifications wait for it")
	}
	for {
		w.Tick(ctx)
		if once {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}
