# 0013 — The agents' permissions: close denied by prefix, the allowlist in --settings

- Status: accepted
- Date: 2026-12-22

## Context
The folders' settings denied `close` with `Bash(*task close*)` and `Bash(*baton close*)` (ADR 0011). Claude Code
matches a rule against the command's text, so a search, a Log line or a commit message that only mentioned the
command was denied too. And nothing was allowed: every `task status` or `go test` went to the permission check.

Claude Code matches a deny prefix rule against each subcommand of a compound command and past the variables in front.
It ignores the **allow** rules of a project's `.claude/settings.json` until the user accepts the trust dialog of that
folder, and a trusted parent does not count (checked with 2.1.356). Every task is a new folder. Allow rules given with
`--settings` apply there.

## Decision
- **Close is denied by prefix**, in each folder's `.claude/settings.json`: `Bash(task close:*)`,
  `Bash(baton close:*)` and the same two by the absolute path of the binaries in PATH, filled in when the file is
  written (`assets.Settings`).
- **The allowlist is in the roles' `settings-200k.json` and `settings-1m.json`**, one of which every role agent starts
  with (`--settings`). baton does not touch Claude Code's trust.
- **What is allowed** is what an agent runs all day and undoes nothing: `task`/`baton` by subcommand, `go test`,
  `dotnet test`, `gh pr view`, herdr's reads. Never the user's gates (`approve`, `stage`), what writes to GitHub
  (`pr`, `pr-body`), or `git -C`, which would allow `push --force` and `reset --hard` in any repository.

## Consequences
- `env …`, `bash -c '…'` or another path to the binary are no longer denied by a fixed rule. In auto mode a line in
  the user's `autoMode.soft_deny` covers them, and **each Claude account needs its own** (the `settings.json` of every
  folder in `claude_dirs`): baton does not write there. In the other modes they ask, as any command that is not
  allowed.
- Reads with `git -C <repo>` still ask in a folder that is not trusted (auto mode judges them). A rule such as
  `Bash(git -C * log:*)` would also match `git -C x -c alias.y='!…' y log`, so there is none.
- A session the user opens by hand in a task folder has the deny rules and the hooks, not the allowlist.
- A new agent command goes in both settings files (`TestAgentSettings` keeps them equal). A `TASK_ROLES_DIR` folder
  needs both files.
- A binary that moves needs `baton doctor hooks --apply`, as a change of multiplexer does (ADR 0009).
