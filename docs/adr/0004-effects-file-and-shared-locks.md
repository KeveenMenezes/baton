# 0004 — The bash task runs baton's effects; both share the bash locks

- Status: accepted; the effects part superseded by 0005 (baton runs most of them itself), the effects file kept for tests only by 0012
- Date: 2026-12-13

## Context
In Fase 2 the bash `task` hands its data and cycle commands (log, lint, rotate, next, summary, accept, finding,
stage, ready, approve, map) to baton, one at a time (ADR 0001). A cycle move does more than write files: it
relabels the herdr workspace, opens or parks role agents, briefs the implementer, notifies the user, closes a task
when it is done. None of that belongs in baton's pure core, and the multiplexer adapters only come in Fase 4. Until
the bash stops writing, two programs also write the same `state.json` and `TASK.md`, sometimes at the same moment
(a hook's Log entry while a command moves the stage).

## Decision
- **Effects are an output.** `cycle` returns, with the new state and its Log lines, a list of effects. The CLI
  appends them to the file named by `BATON_EFFECTS`, one JSON array a line, as `jq -c` prints it:
  `["<task id>","<kind>",args…]` (kinds: `relabel`, `roles`, `exit`, `notify-ready`, `say-implementer`, `brief`,
  `park-role`, `start-tester`, `map-pane`). Without the variable they are dropped. The bash wrapper
  (`task/baton.sh` in the dotfiles) runs each line through the same functions it used before, after baton exits,
  in the task's space (the line's id picks the root, as the bash `cycle_id` does).
  stdout and the exit code stay what the bash printed, so callers (hooks, agents, panels) see no change.
- **One set of locks, the bash's.** Every write is atomic (temp file + rename) under `flock(2)` on the lock the
  bash takes: `<file>.lock` for a `.task/*.json` file, the note itself for `TASK.md` / `EPIC.md` / `LOG.md`. The
  cycle files keep the bash's byte format and every key baton does not know, where it was.
- `BATON_ROOTS` (colon-separated) names the notes roots and `BATON_PROG=task` makes errors read as the bash's;
  both are set by the wrapper. `TASK_BATON=0` sends a command back to the bash path.

## Consequences
- Parity is testable byte for byte: the dotfiles' `baton-parity.sh` runs the same commands both ways, and
  `baton-concurrency.sh` runs both writers at once on one task with no Log entry or stage move lost.
- A message an effect prints comes after baton's last line, not before it (the order of stderr changes, not its
  lines).
- The effects file is a contract with the bash; a new effect kind needs its runner in `task/baton.sh` first (an
  unknown kind is a warning, not an error). It goes away in Fase 4, when the mux adapters run the effects.
- The bash locks are per file, not per task: a command that writes `state.json` and then `TASK.md` is not atomic
  across both, as in the bash. One lock per task comes when the bash no longer writes (Fase 3/5).
