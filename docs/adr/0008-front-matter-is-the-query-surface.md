# 0008 — The front matter is the query surface; the vault's views are Obsidian Bases

- Status: accepted
- Date: 2026-12-13

## Context
After ADR 0007 a task's state was split across two places that could disagree: `status:` in the note's front matter
(active/ativa/done/closed/encerrada) and `stage` in `.task/state.json` (build/check/ship/done/discarded/paused). About
twenty readers (the bash `task`, its hooks, `stats.py`, baton's `status`, `list`, `watch`, `stats`) read one or the
other. The vault opens in Obsidian, whose core Bases plugin queries notes by their front matter; a stage kept in a JSON
file is invisible to it, and the epic's Tasks list was a block of text rewritten by `epic sync` (awk) that went stale
between syncs.

## Decision
- **`stage:` in the front matter is the stage's only home.** Values: build, check, ship, done, discarded, paused, or
  `""` before the first stage. `store.UpdateState` (and the bash `state_apply`) writes it in the note, under the
  note's lock taken after the state's, and drops the `stage` key from state.json, which keeps the history (stage_log),
  rounds, the ready proposal, the plan approval and the check phase. `store.State` (and `state_read`) overlays the
  note's stage, so the cycle code does not change. A note without a front matter keeps its stage in state.json, as
  before.
- **`status:` goes away from task notes.** The status the readers knew is derived (`memory.TaskStatus`, bash
  `task_status`): `closed` with a `closed:` date, `done` on an exit stage (done, discarded), `active` otherwise.
  `task close` writes stage done (discarded stays) and the `closed:` date; an item finished upstream writes stage
  done. Epics keep `status: active|closed`.
- **`parked:` stays a date of its own**, not a stage: parking closes the panes, it does not move the task in the
  cycle, and the auto-park would otherwise rewrite the stage all day and lose the stage it was in.
- **Every reader takes the older format:** a note with `status:` and no `stage:` reads its stage from state.json
  (done/closed read as done, discarded when the state says so) (`memory.TaskStage`, bash `note_stage`).
- **Other fields written only by the CLI:** `repos: [a, b]` (the task's worktrees; added on new, add-repo, close)
  and `prs: ["url", …]` (added by the PR sync; the PR cache stays in `.task/`), inline lists that only grow;
  `ticket`, `parent` and `tags` as before.
- **The views are Obsidian Bases, core only.** `baton doctor vault [--apply]` writes `<notes>/bases/tasks.base`
  (`memory.TasksBase`: open tasks by stage and by epic, parked, closed), overwritten on every run. An epic's note in
  the vault carries an embedded ```` ```base ```` block (`memory.EpicTasksView`) filtered by `epic == this`, in place
  of the generated `<!-- tasks:start/end -->` block; `epic sync` rewrites that block only where it still is (the old
  layout). The bash writes the same view from `task/templates/epic-tasks.base.md`.
- **`baton doctor migrate` converts**, dry run unless `--apply`, idempotent: besides moving notes into the vault
  (ADR 0007) it brings a note to this format in place (`fields`: status → stage, repos; `view`: the epic's block;
  `stage`: state.json drops its copy) and, with `--apply`, writes the `.base`.

## Consequences
- One place to read and change a task's stage; Obsidian, `grep` and the CLI see the same value, and a hand edit of
  `stage:` is what every reader then sees.
- The note is written on every stage change. Its mtime already moved then (the stage change logs a line), so the
  auto-park, which counts the note's mtime as activity, behaves as before.
- An installed baton older than this one keeps writing the stage to state.json while it is in PATH; the overlay
  makes the front matter win, so reinstall baton together with the bash `task`.
- The views depend on Obsidian's Bases syntax (`file.inFolder`, `file.hasProperty`, link comparison with `this`);
  if it changes, `memory.TasksBase`/`EpicTasksView` and the template change together (golden files in
  `internal/memory/testdata/vault/`).
