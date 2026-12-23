package cycle

import (
	"fmt"
	"strings"

	"github.com/KeveenMenezes/baton/internal/model"
)

// RoleOf is the role a stage's work starts with (check: the reviewer; the tester follows it); "" for an exit.
// Ported from cycle_role_of (dotfiles task/cycle.sh).
func RoleOf(s model.Stage) model.Role {
	switch s {
	case model.StageCheck:
		return model.RoleReviewer
	case model.StageBuild, model.StageShip:
		return model.RoleImplementer
	}
	return ""
}

// BriefedRole is the role a briefing is for: "test" the tester, the rest as RoleOf ("plan-approved": the implementer).
func BriefedRole(what string) model.Role {
	switch what {
	case "test":
		return model.RoleTester
	case "plan-approved":
		return model.RoleImplementer
	}
	return RoleOf(model.Stage(what))
}

// reviewScope says what the review covers: the whole change until one review has finished, then only what came after
// the commits that one was given (reviewed: "<repo>@<sha> …").
func reviewScope(reviewed string) string {
	if reviewed == "" {
		return "Scope: the whole change (no review of it has finished yet), in every repository and branch of the task (production ports too, checked against develop). First verify any open finding listed below."
	}
	var diffs []string
	for _, r := range strings.Fields(reviewed) {
		if repo, sha, ok := strings.Cut(r, "@"); ok {
			diffs = append(diffs, fmt.Sprintf("git -C %s diff %s", repo, sha))
		}
	}
	return "Scope: a delta review. First verify every open finding (listed below), then review only what changed since the last finished review: " +
		strings.Join(diffs, "; ") + " (after a rebase: git range-diff against that sha, leaving out what the base branch brought). The code before it is already reviewed: read it only to judge the delta. A repository not named here is new: review all of it."
}

// Briefing is the message a role gets when its part starts: what (a stage, "plan-approved" or "test"), the part's
// instructions and the role's own extra ones (extra: config.toml's [roles.<role>] brief, the place for company tools),
// then where the cycle stands (Snapshot.Brief). Ported from cycle_briefing (dotfiles task/cycle.sh).
func Briefing(id, what string, s Snapshot, extra string) string {
	var part string
	switch what {
	case "build":
		if s.State.PlanApproved {
			f := BlockingText(s.Rev)
			if f != "" {
				f = " — these findings first: " + f
			}
			part = "this round comes back from the check; the plan stays approved. Fix what came back" + f + " (a failed test: its reproduction is in TASK.md's Log or LOG.md), then task ready . check: the check starts by itself."
		} else {
			part = `write the plan in TASK.md (a "## Plan" section, in the user's language, usually Brazilian Portuguese) and the acceptance criteria with task accept . add "<criterion>" --step "<how to verify>"… (from the QA card when there is one; the "## Acceptance" section of TASK.md is just the line: task accept . list — an older Markdown list there is converted now). The plan also says whether the change needs the check (a fresh reviewer, then the tester): yes when it is large or risky, touches money, data or infra, or several systems; no for a small, local, low-risk change — with one line why. Then run task ready . build --note "plan: <one line>" --check "yes|no: <why>" and wait: the user approves the plan and the check decision (gate 1). After the approval you code, test and document without asking again.`
		}
	case "plan-approved":
		if !s.State.CheckNeeded() {
			part = "the user approved the plan, with check: no. Now write the code, the automated tests and the docs, without asking again. When it is done: task ready . check (no reviewer or tester this time: it goes straight to ship)."
		} else {
			part = "the user approved the plan. Now write the code, the automated tests and the docs, without asking again. When it is done: task ready . check (the check starts by itself: a fresh reviewer, then the tester)."
		}
	case "check":
		part = `fresh review, read-only. Skip style; report only correctness, security, data and behaviour problems. Use the skill agent-skills:code-review-and-quality, and agent-skills:security-and-hardening when the change touches money, auth or personal data. ` + reviewScope(s.State.Reviewed) + ` Record each finding: task finding . add <blocking|minor> <file[:line]> "<summary>"; mark fixed ones: task finding . set <id> fixed. When done: task ready . check --note "review done" (an open blocking finding sends the task back to build by itself; otherwise the tester starts).`
	case "test":
		part = `run every acceptance criterion (listed below; an older task without criteria: the ## Acceptance section of TASK.md) for real and record each one: task accept . pass|fail <id> --note "<evidence>" (only you flip them). Skills: agent-skills:test-driven-development (a bug = a failing test first), agent-skills:browser-testing-with-devtools (front ends), postman:api-testing (HTTP). Write no feature code. All pass: task ready . ship --note "<evidence>" (the user decides to ship). A failure: task ready . build --note "repro: <steps>" (back to build by itself).`
	case "ship":
		part = `prepare the pull request: task pr-body . gives the description (posting needs the user's approval). Colleague comments come to you as input; a change they ask for: task ready . build --note "PR round: <summary>" (back to build by itself).`
	}
	part = Named(part, s.Prog)
	round := ""
	if s.State.Rounds > 0 {
		round = fmt.Sprintf(" (round %d)", s.State.Rounds)
	}
	if extra != "" {
		part += " " + extra
	}
	return fmt.Sprintf("Task %s, %s%s. Your part: %s Keep the first line of TASK.md Next step current (one sentence, in English; the block under it is written by task); talk to the user in their own language (usually Brazilian Portuguese). %s",
		id, what, round, part, s.Brief())
}
