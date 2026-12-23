# 0013 — One action layer, and an undo instead of a question

- Status: accepted
- Date: 2026-12-22

## Context
The same action (approve, set the stage, park, ask the agent for a stage) had another key, another code path and
another confirmation in the hub, the cycle panel, the board and the command line. `approve` wiped a pending proposal
that was not the plan. Two helpers asked questions, and with no terminal one took it as a yes. Reversible moves asked
as much as the ones that cannot be taken back, so the user learned to confirm without reading.

## Decision
- **One layer.** `baton act advance|stage|park|ask|undo <id> [stage]` never asks and prints one line. Every screen
  calls it; `stage`, `approve`, `park` and `cycle --ask-stage` stay for scripts, over the same code. `advance`
  confirms what waits (the plan, a stage proposal, a merged ship) and refuses when nothing does; `approve` is the
  plan's gate only and refuses when another proposal is pending.
- **One keymap.** `y` advance, `s` stage, `p` park, `a` ask, `z` undo, from one table (`internal/tui/keys.go`) that
  the help texts read too. A key of one screen only never takes one of these. The panels that live beside an agent
  ignore `q`: ctrl-c closes them.
- **Undo, not a question.** A stage move and a park run at once and are kept for 60 seconds in `.task/undo.json`
  (the state before and after, and what was on screen). The undo refuses after that, or when the state changed since.
  Undoing the park of a task that was not on screen only takes the mark away. In the hub `z` means the last move made
  there when that move took the task out of the list, not the row now selected.
  It writes the stage log like any move. The plan's approval has none: it is a gate, and the implementer starts at
  once.
- **A question only for what cannot be taken back:** closing a task with an unmerged branch, and a write to GitHub or
  Azure. `host.Ask` is the only helper: one key, y or s; no terminal is a no; `--yes`/`-y` answers it.
- **Strict flags.** `e.parse` takes flags in any position and refuses an unknown one: a `--yes` that is ignored in
  silence is worse than an error.

## Consequences
- A new screen gets the actions by calling `tui.Act`; a new action is one verb and one row of the table.
- The undo cannot take back what an agent already did: a role that was briefed keeps its message. It restores the
  state, reopens what the park closed and starts again the roles that were running, with their sessions.
- `park` and a stage move may close the pane the command runs in: the undo is written before the effects, and `act`
  ignores the hang-up.
- Scripts that passed an unknown flag now fail; the second names of a command run but are out of `baton help`.
