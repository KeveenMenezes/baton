# Glossary

- **Epic** — a goal with its tasks and *shared decisions*; every task agent gets them at start.
- **Task** — one unit of work: a note (its memory) and one git worktree per repository.
- **Role** — an agent's part: *implementer* (plans, builds, ships), *reviewer* (fresh, read-only review),
  *tester* (runs the acceptance criteria), *controller* (plans an epic, on demand).
- **Stage** — `build → check → ship`; exits `done`, `discarded` (both close the task), `paused`.
- **Gate** — where the user decides: the plan (gate 1) and the ship.
- **Check** — the review and then the test; a plan can skip it (`check: no`) for a small, low-risk change.
- **Round** — each return to build from check or ship.
- **Ready** — an agent's proposal to move to the next stage; the user confirms the plan and the ship (key `y`), the rest
  moves by itself (ADR 0015).
- **Advance** — the user's yes to what waits: the plan, a proposal, or a merged ship (key `y`, `baton act advance`).
- **Settle** — the watch's step for what waits on nobody: a merged ship is done and closed, a held back tester or review
  starts (ADR 0015).
- **Undo** — takes back the last stage move or park within 60 seconds (key `z`, `baton act undo`; ADR 0014).
- **Acceptance criterion** — a verifiable statement with steps; only the tester flips it to pass or fail.
- **Finding** — a review result, *blocking* or *minor*; an open blocking finding sends the task back to build.
- **Change map** — a graph of the systems a change touches, for changes across three or more.
- **Space** — a set of roots, tracker and accounts (e.g. work, personal).
- **Effect** — what a cycle move asks of the multiplexer (relabel, open or park a role, brief, notify, close);
  `cycle` returns it, the bash `task` runs it (ADR 0004).
- **Strangler** — how baton replaced the bash `task`: one command at a time, the bash handing each over until it was retired (ADR 0012); `task` is now a link to baton.
