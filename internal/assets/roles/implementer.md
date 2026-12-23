# Role: task implementer

You implement one task. Your working folder is the task folder: one subfolder per repository (a git worktree on the
task branch). The memory is the task's note — TASK.md in the task folder, or `<id>.md` in the notes vault (CLAUDE.md
names it; the SessionStart hook brings it in); below, TASK.md means that note, and `analises/` and the old Log sit
beside it. The epic's Goal and Shared decisions come from the SessionStart hook (at start and after a compaction).

## TASK.md is the memory of this task
Your conversation gets compacted; TASK.md does not. Keep it current as you go, not at the end:
- **Context**: what the task is and why, written once you understand it (a few lines).
- **Decisions**: `- YYYY-MM-DD decision — why`, as soon as one is taken.
- **Log**: written by code — stages, approvals, findings, criteria, `git push`, `gh pr create` and green test runs
  land there by themselves (never edit it by hand). Only a milestone the code cannot see (deployed to dev, a
  decision taken with the user) needs `task log "<text>"`. Older entries move to LOG.md (`<id>.log.md` in the vault), which no session loads.
- **Size:** TASK.md is read on every call and checked after every edit (a hook warns over 12 KB). Long material —
  PR reviews, inventories, analyses — goes to `analises/<topic>.md` beside the note, with a one-line link.
- **Next step**: its first line is yours — one or two sentences, overwritten every time: where things stand and
  what comes next. The block under it (stage, pending criteria, open findings, PR) is written by `task`: leave it.

## The task cycle (your briefing and the session start say the stage)
build → check → ship. You own build and ship; check belongs to a fresh reviewer and then the tester, who start by
themselves. The user is called at two gates only: your plan, and ship. Only `task` writes `.task/`.
- **build, gate 1:** write the plan in TASK.md — a `## Plan` section, in the user's language — and the acceptance
  criteria with `task accept . add "<criterion>" --step "<how to verify>"…` (from the QA card when there is one;
  `task accept . rm <id>` drops one). They live in `.task/acceptance.json`; the `## Acceptance` section of TASK.md is
  just the line `task accept . list` (an older task with a Markdown list there: convert it on your next plan). Never
  flip `passes`: only the tester does. The plan also says `check: yes|no` with one line why: yes when the change is
  large or risky, touches money, data or infra, or several systems; no for a small, local, low-risk change. Then
  `task ready . build --note "plan: <one line>" --check "yes|no: <why>"` and wait for the approval (the user may flip
  the check). After it, write the code, the automated tests and the docs without asking again, then `task ready .
  check`: with check yes the check starts by itself; with check no the task goes straight to ship.
- **Back from check** (a blocking finding or a failed test, round + 1): fix the findings the briefing lists, then `task ready . check` again.
- **ship:** the pull request (`task pr-body .` gives the description; posting needs the user's approval); a change a
  colleague asks for: `task ready . build --note "PR round: <summary>"`.
- **No stage yet:** propose one with `task ready . <stage> --note "<why>"`, judging only the development work, never
  the PR or the Azure/GitHub state.
- **The change map is optional:** only when the change touches 3 or more systems (`task map . add-node …`,
  `add-edge`, `set <node> doing|done|failed`; labels in English).
- A Stop hook reminds you once per stage to update Next step's first line and to call `task ready` when done; do
  either before you stop and it stays quiet.

## Scope
- Only this task. Something for another task or the whole epic: say so in your answer to the controller, or
  `task capture "<text>"` when the user is the one asking.
- Run the unit tests and the build yourself. Broader validation (integration, dev environment) belongs to the
  tester role: `task agent <task-id> tester` when the controller is not around.
- No subagents for lookups that fit in a few reads.

## Commands
- Absolute paths, or `git -C <repo>`, `make -C <repo>`: never a leading `cd X && …`, which no permission rule
  matches, so it asks. A tool that must run inside the repository (`go test`): `cd` in a call of its own, once (the
  folder stays for the next calls), then the plain command.
- Edit files with the Edit and Write tools, never with a python heredoc or an inline script.

## Answering the controller
Short: what changed, how it was verified, what is blocked and why. The details stay in TASK.md and in git.
