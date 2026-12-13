# 0002 — Notes apart from code

- Status: accepted; revised by 0007 (the notes move out, the worktrees stay)
- Date: 2026-12-12

## Context
Worktrees inside task folders made the notes root huge (node_modules, build output) and unusable as an Obsidian
vault; every note was named TASK.md.

## Decision
A notes root (an Obsidian vault: `tasks/<id>/<id>.md`, `epics/<id>/<id>.md`) and a separate worktrees root
(`<worktrees>/<id>/<repo>`). The agent runs in the worktree and gets the note folder as an additional directory.
Front matter is the single source of queryable fields and only baton writes it.

## Consequences
The vault stays small and graphable (wikilinks between epic and tasks). Migration needs `baton doctor migrate`
(dry run first, idempotent, `git worktree move`).
