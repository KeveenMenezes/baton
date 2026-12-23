# 0015 — Two gates; everything else moves by itself

- Status: accepted
- Date: 2026-12-23

## Context
The user approves the plan and the ship. Around those two gates they also put a new task in build, confirmed a second
review, moved a merged task to done, closed it with another command and found out alone that the tester waited for an
environment. Each step was a question with one possible answer, and a forgotten one left the task standing.

## Decision
- **Open starts the build.** A task with no stage goes to `build` (by baton) when its implementer comes up. A task made
  for a review (a reviewer, no stage) keeps none. A closed task that is opened gets its worktrees back from the note's
  Repositories block and returns to `build`; `closed:` goes last, so an open that failed on the way is done again whole.
- **Done is closed.** The move to `done` or `discarded` closes the task in the same step; the branches stay. It does
  not close with uncommitted changes or a working agent. Code that is not merged gets one question; `--yes` or no
  terminal is a no there. The message says what kept the task open.
- **Merged** means that the worktree's commits are in: in the head of its merged pull request (a squash leaves no other
  trace) or in origin's default branch. A `MERGED` pull request alone says nothing about commits made after it.
  A pull request merged before the task's last way back to build belongs to the round before and does not count.
- **The watch does the waiting** (`settle`, on every tick): a `ship` task whose pull requests are all merged is done
  and closes; so does a task whose upstream item closed; a tester held back by the preflight starts once it passes; a
  fresh review starts once the running reviewer stops. What cannot move is notified once while it lasts.
- **Not knowing is not idle.** With the multiplexer down nothing closes by itself, since an agent may be at work; a
  reviewer or a tester that could not start stays pending, and the watch tries it again on every tick. The user's own
  `close` and `relink` go on when no server runs (or none is installed), and refuse on any other failure.
- **New code during the check** (`ready . check` by the implementer, known by its session, or by its pane after a
  `/clear`) starts a fresh review with no question. It covers the delta: `reviewing` in state.json is the commits a
  reviewer was given, and they become `reviewed` when it finishes. A review cut short reviewed nothing, so with none
  finished the next one covers the whole change. An agent nobody can name never ends a review. The tester cannot propose the ship while a review is open.
- **An agent's command never closes a task**, not even by moving it to `done`: the deny rules of ADR 0013 hold for the
  close inside the stage move. The watch and the user's keys do it.
- **The panels open by default** (`panels` in config.toml, `TASK_CYCLE`), and the messages name the key (`y` in the
  cycle panel or the hub), never a stage command to type.

## Consequences
- Tasks already in `done` before this rule are not closed in bulk: `status` flags them (`done but not closed`), and
  `PR merged → done` marks a ship the watch has not reached yet.
- Work merged straight to the default branch, with no pull request, needs the user's `done`: the watch cannot tell a
  branch with nothing new from a merged one.
- Without the watch running the merge moves nothing; `y` still does it.
- A worktree is removed with no question when it is clean and merged; ignored files in it go too.
- An agent can still run `approve`: baton tells a user's typed command from an agent's only by the environment.
