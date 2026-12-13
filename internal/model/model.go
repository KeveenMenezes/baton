package model

import "time"

// Stage is a step of the task cycle (build → check → ship) or one of its exits (done, discarded, paused).
type Stage string

// The cycle and its exits.
const (
	StageNone      Stage = ""
	StageBuild     Stage = "build"
	StageCheck     Stage = "check"
	StageShip      Stage = "ship"
	StageDone      Stage = "done"
	StageDiscarded Stage = "discarded"
	StagePaused    Stage = "paused"
)

// Role is an agent's part in a task or an epic.
type Role string

// The roles.
const (
	RoleImplementer Role = "implementer"
	RoleReviewer    Role = "reviewer"
	RoleTester      Role = "tester"
	RoleController  Role = "controller"
)

// Epic groups tasks under one goal and its shared decisions.
type Epic struct {
	ID    string
	Title string
}

// Task is one unit of work: a note (its memory) plus one git worktree per repository.
type Task struct {
	ID     string
	Title  string
	Epic   string // the epic's ID; empty when the task has none
	Ticket string // tracker reference (owner/repo#n, AB#id); empty when local
	Repos  []string
}

// Transition is one entry of a task's stage history.
type Transition struct {
	From, To Stage
	At       time.Time
	By       string // "user", "implementer", …
}

// Ready is an agent's proposal to move on; the user confirms it.
type Ready struct {
	Next Stage
	Note string
}

// State is the cycle state of a task (today's .task/state.json).
type State struct {
	Stage        Stage
	Rounds       int  // times the task came back to build from check or ship
	CheckNeeded  bool // the plan's check decision: a fresh reviewer, then the tester
	PlanApproved bool
	Ready        *Ready
	History      []Transition
}
