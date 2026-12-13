# Glossary

- **Epic** — a goal with its tasks and *shared decisions*; every task agent gets them at start.
- **Task** — one unit of work: a note (its memory) and one git worktree per repository.
- **Role** — an agent's part: *implementer* (plans, builds, ships), *reviewer* (fresh, read-only review),
  *tester* (runs the acceptance criteria), *controller* (plans an epic, on demand).
- **Stage** — `build → check → ship`; exits `done`, `discarded`, `paused`.
- **Gate** — where the user decides: the plan (gate 1) and the ship.
- **Check** — the review and then the test; a plan can skip it (`check: no`) for a small, low-risk change.
- **Round** — each return to build from check or ship.
- **Ready** — an agent's proposal to move to the next stage; the user confirms.
- **Acceptance criterion** — a verifiable statement with steps; only the tester flips it to pass or fail.
- **Finding** — a review result, *blocking* or *minor*; an open blocking finding sends the task back to build.
- **Change map** — a graph of the systems a change touches, for changes across three or more.
- **Space** — a set of roots, tracker and accounts (e.g. work, personal).
