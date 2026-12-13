// Package cycle is the task's state machine: build → check → ship, back to build for a new round, and the exits
// done, discarded and paused. Pure functions over model types: no I/O, no clock (callers pass the time).
//
// It is the reference package for conventions in this repository: small exported API, table-driven tests,
// behaviour ported from the bash `task` with the source line cited.
package cycle
