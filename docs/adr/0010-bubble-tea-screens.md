# 0010 — The live screens in Bubble Tea; their actions through the bash task until Phase 5a

- Status: accepted
- Date: 2026-12-13

## Context
The screens the user keeps open all day are bash: the epic board (`task/board.sh`), the hub/picker of the herdr
popup (`task/hub.sh`), the cycle panel (`task cycle <id> --watch`), the map panel (`map render --watch`) and the tab
trail (`task/visual.sh`). Each one draws by hand with ANSI escapes, reads its data through jq/python on every frame
and handles keys with `read -t`. Phase 5 retires the bash, so the screens move to Go. Their actions (open, park,
autopark, approve, stage, agent, new, relink…) are still bash commands until Phase 5a ports them.

## Decision
- **Bubble Tea v2** (`charm.land/bubbletea/v2`), the runtime of gh-dash: the alternate screen, the frame diff,
  resize, ctrl-c and restoring the terminal come with it. A frame is a string, so it is tested as a golden. The
  frames keep the bash's colors (24-bit SGR, the palette of `visual.sh`) and its layout arithmetic, written by hand
  in `tui` rather than through lipgloss, so `--once` stays byte for byte the bash's; lipgloss comes in only where a
  screen needs its layout. The module's `go` directive moves to 1.26 (Bubble Tea v2 needs it).
- **`internal/tui`**: the palette, `Cut` (the bash's character cut), the timers and the `Actions` port. One
  subpackage per screen with a pure `Frame` (golden in `testdata/`) and an `Update` tested by messages through
  `tuitest` (keys, a model driven without timers). It may import the pure packages (`model`, `cycle`, `board`,
  `mapgraph`, `memory`) and nothing that touches disk, processes or the network: the data come from `internal/cli`
  as functions, the actions through the port.
- **Actions through the bash `task`** (`tui/bashtask` runs `TASK_BIN`, as `watch/bash` does): one path, the same
  effects and messages as today. When Phase 5a ports a command, only the adapter changes. Approve, stage and check go
  through `task` too.
- **The text the bash prints stays the same:** `board --once` and `--json` match the bash's output, so the e2e
  checks run on both paths, and the bash delegates each screen with `baton_on` (`TASK_BATON=0` goes back to it).
- **Timers that `baton watch` already runs are not run twice:** the board and the hub pane run the auto-park only
  while `autopark.stamp` is older than `TASK_AUTOPARK_EVERY` (the watch keeps it fresh), and touch it when they do;
  the cycle panel drops its PR tick (the watch's ship tick does it).

## Consequences
- The screens are tested without a terminal: goldens per width (wide, narrow, glyphs) and key sequences against a
  fake. The live redraw, resize and terminal restore are Bubble Tea's, checked by the e2e on the real binary.
- New dependencies: Bubble Tea and its Charm modules; a Bubble Tea major upgrade touches every screen.
- Until 5a an action costs a bash start, as today. `board --restart` (it drives a herdr pane) and `visual sync`
  (it needs workspace rename and groups in the mux port) stay in the bash until 5c.
