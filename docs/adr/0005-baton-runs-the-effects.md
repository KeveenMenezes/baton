# 0005 — baton runs the cycle's effects through the mux port; baton watch replaces task watch

- Status: accepted (supersedes the effects part of ADR 0004)
- Date: 2026-12-13

## Context
Until now baton only read the multiplexer (the 2b `Snapshot`): every effect of a cycle move went back to the bash
in `BATON_EFFECTS` (ADR 0004), and the daemon that syncs epics, parks tasks and notifies blocked agents was the bash
`task watch` under launchd. Fase 4a gives the `mux` port its writes (tabs, panes, metadata, notifications, agents)
and an agent runtime (`agent/claude`), so baton can do this work itself. Opening a task on screen (`task_up`:
workspace, panes, WIP), closing and parking it, the preflight and the map pane are Fase 4b/5.

## Decision
- **`internal/screen` runs the effects** that find the task already on screen: `relabel`, `notify-ready`,
  `say-implementer`, `park-role`, `brief` and `roles` (the previous role parked, a fresh reviewer every check — every
  session that made way, a reviewer's cleared with /clear too, goes to `previous_reviewer` — sessions resumed from `session_<role>`, the briefing text of `cycle_briefing`). Only the task's own workspace
  counts.
- **What it does not run goes back, in order.** `exit` (done, discarded, paused), `start-tester`, `map-pane`, an
  unknown kind, and `brief`/`roles` when the task is not on screen are written to `BATON_EFFECTS` as before; once one
  goes back, every later effect goes with it, so the bash runs them in their order. An `exit` to a stage that is not
  an exit is a no-op in the bash and is dropped.
- **Falling back.** `TASK_BATON_EFFECTS=bash` (or `BATON_MUX=none`) sends every effect to the bash, without
  reinstalling anything. A herdr that does not answer is not an error: the state and the Log are written first, and
  the effect only warns with the bash's message.
- **`baton watch`** (`internal/watch`) is the daemon: the same stamps and files in `~/.cache/task` and the same log
  lines as `task watch`, so either can run. The loop, the stamps, the blocked-agent notification and the ship tick
  (pr.json TTL, `.task/pr.sync.lock`) are native; what is still a bash command (`epic sync --all` from the home
  checkout only, `autopark`, the PR sync and nudge via the hidden `task __cycle-tick`) runs as a `task`
  subprocess (`watch/bash`). `baton watch install` writes a launchd agent with the bash one's label
  (`dev.task.watch`), running baton with the roots, `TASK_BIN` and `PATH` of the shell that installed it; the bash
  `task watch` delegates to baton when it has `watch`.

## Consequences
- Fewer bash processes per cycle move (the common moves no longer spawn the bash effect runner), and the effects are
  tested in Go against an in-memory multiplexer (`mux/fake`).
- `BATON_EFFECTS` stays as a contract with the bash for the effects listed above; it goes away when Fase 4b/5 ports
  opening, parking and closing tasks.
- The launchd agent keeps a copy of the roots: moving a space means `task watch install` again.
- Each tick that has a task in ship and something to do still starts one bash (`__cycle-tick`); porting `pr_sync`
  removes it.
