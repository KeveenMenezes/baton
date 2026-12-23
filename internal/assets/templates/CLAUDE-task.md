# Task {{LABEL}} (epic: {{EPIC_LABEL}})

This folder holds one task: one subfolder per repository (git worktree on the task branch). The task's note
is its memory; the epic's Goal and Shared decisions are added by the SessionStart hook in .claude/settings.json.
Both come back after a compaction.

@TASK.md

- Work inside the right repository's subfolder; the task folder itself holds no code.
- Keep the note current: Context, Decisions and the first line of Next step. The Log and the block under Next step
  are written by `task` and its hooks (pushes, PRs, green tests, stages); older Log entries move to the log
  file beside it (LOG.md, or `<id>.log.md`), long material to `analises/` beside it.
- The task cycle: the stage, the acceptance criteria and the open findings come in your briefing and at session
  start; when your part is done, `task ready . <next> --note "…"` (the user is asked only for the plan
  and the ship, by key). Only the tester flips
  criteria. The change map: `task map . order|set <node> doing|done|failed`. Never edit `.task/` by hand.
