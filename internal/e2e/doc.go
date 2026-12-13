// Package e2e runs the baton binary end to end, as a user or an agent does: it builds ./cmd/baton once, lays out
// task roots in a temp folder (notes, epics, git worktrees, fake herdr and gh scripts) and runs commands in them.
//
// Suites (all in _test.go files; this package has no code of its own):
//   - golden_test.go: the bash `task`'s behaviour, recorded once from the bash (TASK_BATON=0) into testdata/bash/
//     before the bash was retired (`go test ./internal/e2e -run Golden -bash <dotfiles>/bin/task`); baton must
//     give the same stdout, stderr, exit code and files. It replaces the parity scripts of the dotfiles.
//   - cycle_test.go, vault_test.go, concurrency_test.go, …: the e2e cases of the bash suites, with mux fake/none.
//   - tmux: BATON_E2E_TMUX=1 (CI sets it); herdr: build tag herdr and E2E_SESSION (its own herdr session, never
//     the user's); a real Claude: BATON_E2E_CLAUDE=1 (local only).
package e2e
