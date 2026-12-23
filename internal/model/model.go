package model

import "strconv"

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
	Dir    string // the task's folder (its note is Dir/TASK.md)
}

// Stamp is when something happened, as the state file keeps it: local time with its offset
// ("2006-01-02T15:04:05-0700") and the Unix seconds.
type Stamp struct {
	At string
	TS int64
}

// Transition is one entry of a task's stage history (stage_log).
type Transition struct {
	Stage Stage
	From  Stage // StageNone for the first one
	Stamp
	By string // "user", "agent", …
}

// Ready is an agent's proposal to move on; the user confirms it. Kind "plan" is the plan waiting for gate 1, with
// the plan's check decision.
type Ready struct {
	Next Stage
	From Stage
	Stamp
	Note     string
	Kind     string
	Check    string // yes | no; "" when the proposal carries none
	CheckWhy string
}

// Check phases: the fresh reviewer first, then the tester.
const (
	PhaseReview = "review"
	PhaseTest   = "test"
)

// State is the cycle state of a task (.task/state.json).
type State struct {
	Stage        Stage
	StageLog     []Transition
	Ready        *Ready
	Rounds       int  // times the task came back to build from check or ship
	PlanApproved bool // gate 1
	CheckPhase   string
	EnvBlocked   []string // what only the user can fix before the tester starts
	Check        string   // the plan's check decision: yes | no; "" before there is one (counts as yes)
	CheckWhy     *string  // nil: null (approved with no reason given)
	Reviewing    string   // the commits the running reviewer was given, "<repo>@<sha> …"
	Reviewed     string   // those of the last finished review ("": none yet): the next one starts from them
}

// CheckNeeded reports whether the task goes through the check (no decision counts as yes).
func (s State) CheckNeeded() bool { return s.Check != "no" }

// Criterion is one acceptance criterion (.task/acceptance.json); only the tester flips Passes.
type Criterion struct {
	ID          string
	Description string
	Steps       []string
	Passes      bool
	At          string // when it was last run; "" when never
	Note        string
}

// Finding is one review finding (.task/review.json).
type Finding struct {
	ID       string
	Severity string // blocking | minor
	File     string
	Line     int // 0 when none
	Summary  string
	Status   string // open | fixed | accepted
	SHA      string // the commit the reviewer looked at
}

// Loc is "file[:line]".
func (f Finding) Loc() string {
	if f.Line != 0 {
		return f.File + ":" + strconv.Itoa(f.Line)
	}
	return f.File
}

// PR is one pull request of the task, as the last sync saw it (.task/pr.json): the repo is the worktree's folder
// name, Me the login gh answered as, Comments the reviews, comments and inline comments with a body.
type PR struct {
	Repo     string    `json:"repo"`
	Number   int       `json:"number"`
	URL      string    `json:"url"`
	State    string    `json:"state"`
	Draft    bool      `json:"draft"`
	Merged   bool      `json:"merged"`
	MergedAt string    `json:"merged_at,omitempty"` // RFC 3339; "" in files written before it existed
	Head     string    `json:"head,omitempty"`      // the last commit; "" in files written before it existed
	Me       string    `json:"me"`
	Comments []Comment `json:"comments"`
}

// Comment is a comment on a pull request: ID is "r<id>" (a review's body), "c<id>" (a conversation comment) or
// "i<id>" (an inline comment, with Path and Line); At is the time GitHub gave (RFC 3339).
type Comment struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"` // review, comment, inline
	Author string `json:"author"`
	Body   string `json:"body"`
	Path   string `json:"path,omitempty"`
	Line   int    `json:"line,omitempty"`
	At     string `json:"at"`
	Repo   string `json:"repo,omitempty"`   // set on a comment taken out of its PR
	Number int    `json:"number,omitempty"` // idem
}

// PRs is the task's pull requests; Stale when the last sync failed and these are older; Fetched the Unix time of
// the sync.
type PRs struct {
	PRs     []PR  `json:"prs"`
	Fetched int64 `json:"fetched"`
	Stale   bool  `json:"stale"`
}
