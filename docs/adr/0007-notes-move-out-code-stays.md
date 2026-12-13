# 0007 — The notes move to a vault, the code stays where it is

- Status: accepted (revises 0002)
- Date: 2026-12-13

## Context
ADR 0002 split notes from code by moving the worktrees out of the task folders into a worktrees root, leaving the
old root as the notes vault. Moving the code has a price: `git worktree move` in every repository, a new working
folder for every agent, and Claude Code keys its transcripts by working folder, so every saved session would need
relinking to resume. The notes are a few kilobytes a task; the worktrees are gigabytes. Moving the notes is the
cheaper half of the same split.

## Decision
- **The notes move out; the code folder stays.** Per space, `config.toml` `notes` (env `BATON_NOTES`, colon-separated
  and positional to `BATON_ROOTS`; the bash `task` passes `TASK_NOTES` / `TASK_PERSONAL_NOTES`) names the vault:
  ```
  <notes>/tasks/<id>/<id>.md · <id>.log.md · .task/ · analises/
  <notes>/epics/<id>/<id>.md · <id>.log.md · analises/
  <root>/<id>/<repo>…  + CLAUDE.md + .claude/settings.json   (the agent's working folder, unchanged)
  <root>/_epics/<id>/  + CLAUDE.md + .claude/settings.json   (the controller's working folder, unchanged)
  ```
  `root` keeps its meaning (the code folders, and the notes not migrated yet). The vault and the root must be apart.
- **Both layouts at once.** `store` resolves a task or an epic in the vault first, then in the old layout
  (`<root>/<id>/TASK.md`, `<root>/_epics/<id>/EPIC.md`); `Ref` carries `Dir` (code), `NoteDir` and `Note`. A space
  without `notes` keeps the old layout, and new tasks and epics go to the vault when there is one. The log's name
  follows the note's: `TASK.md` → `LOG.md`, `<id>.md` → `<id>.log.md`, with a `[[<id>.log]]` pointer.
- **The epic is a wikilink** in the vault: `epic: "[[<epic>]]"`. Every reader takes off the brackets (and a
  `|label`), so the two forms read the same.
- **The note reaches the agent through the SessionStart hook**, on every start (startup, resume, clear, compact),
  not through `@import`: Claude asks to approve an import from outside the folder, once per folder, which would stop
  every reviewer and tester. The agent is started with `--add-dir <the note's folder>`, so it reads and edits the
  note without a prompt. Not `permissions.additionalDirectories` in the code folder's `.claude/settings.json`: a
  folder whose project settings add directories makes Claude ask the trust question again, in every new task folder,
  even under a trusted parent (seen in the end-to-end test). The hooks find the note with no config from the line
  in CLAUDE.md that names it (with cwd elsewhere, from the session's project folder, `CLAUDE_PROJECT_DIR`). A bare
  `<X>/<X>.md` is a note only at `<vault>/tasks|epics/<id>/` of a configured vault (a path the hooks name directly:
  that shape), so a repository's `docs/docs.md` is never taken for one.
- **`baton doctor migrate [<id>…|--all] [--apply] [--include-idle]`** (`task doctor migrate`): a dry run unless `--apply`; under the
  task's lock it moves the note, its log, `.task/` and `analises/` (a rename; copy and remove across disks),
  converts `epic:`, rewrites CLAUDE.md to name the note, and logs it. Idempotent: a migrated task is skipped and a
  migration cut short finishes on the next run. It refuses, changing nothing, while one of the task's agents is
  working or waiting on the user (the multiplexer's snapshot; an unreadable multiplexer refuses too), and while a
  live idle session sits in its folders: that session holds the old note in its context and would edit it there,
  an edit the vault's copy then hides. `--include-idle` migrates anyway and lists those sessions to restart. A
  writer that resolved the task before the move follows it: a cycle file's or note's lock that moved while awaited
  (or a folder that is no longer the task's) is resolved again by the id, so nothing is written to the old place
  (the bash `with_lock` stops with "run it again"). Anything else
  in the folder (qa/, inputs, credential files) stays with the code: nothing sensitive goes to the vault.

## Consequences
- The vault is small and graphable (epic ↔ task by wikilink) and holds no code; Obsidian opens it.
- No worktree moves, no new working folders, no transcript relinking: agents resume as before.
- Two layouts to read until every task is migrated: `store` and the bash helpers carry both; dropping the old one
  is a later change.
- A task's folder is now two folders; `task path` stays the code folder and the note's path is in CLAUDE.md.
- Still to do (Fase 3b): the stage in the front matter, Obsidian Bases views, the epic's Tasks block as a view.
