package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/KeveenMenezes/baton/internal/agent"
	"github.com/KeveenMenezes/baton/internal/cycle"
	"github.com/KeveenMenezes/baton/internal/memory"
	"github.com/KeveenMenezes/baton/internal/model"
	"github.com/KeveenMenezes/baton/internal/store"
	"github.com/KeveenMenezes/baton/internal/tracker"
)

// The PR round (spec §6): pr sync reads the PRs of the task's branches into .task/pr.json; pr comments hands the
// colleagues' new comments to the implementer; pr drafts posts the replies it drafted (only with the user's yes)
// and copies the nudge; pr body writes the description. Nothing reaches GitHub without the user's key press (d, or
// --post --yes). Ported from the PR rounds of dotfiles task/cycle.sh.

const prUsage = "pr <id|.> sync | comments [--send] | drafts [--post [--yes]|--dry-run] | body [--post [--yes]|--dry-run]"

// lifeReviews is the PR round's GitHub; tests swap it for a fake.
var lifeReviews = func(e *env) tracker.Reviews { return e.github() }

func init() {
	register(Command{Name: "pr", Usage: prUsage,
		Summary: "the PR round: sync the PRs and comments, hand the new comments to the implementer, post the drafted replies, the description",
		Run:     runPR})
	register(Command{Name: "pr-body", Hidden: true, Usage: "pr-body <id|.> [--post [--yes]]",
		Summary: "the PR description: the context and the change map as Mermaid (posted only with --post and a yes)",
		Run: func(args []string, out, errw io.Writer) error {
			return runPR(append(slices.Clone(args), "body"), out, errw)
		}})
	register(Command{Name: "__cycle-tick", Usage: "__cycle-tick <id> [--sync]", Run: runCycleTick})
}

func tail(list []string, i int) []string {
	if i < len(list) {
		return list[i:]
	}
	return nil
}

func runPR(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	var send, post, yes, dry bool
	args, err = e.parse(prUsage, args, 2, opts{"--send": &send, "--post": &post, "--yes": &yes, "--dry-run": &dry})
	if err != nil {
		return err
	}
	if len(args) < 2 || args[0] == "" {
		return e.usage("%s", prUsage)
	}
	switch sub := args[1]; {
	case send && sub != "comments", (post || yes || dry) && sub != "drafts" && sub != "body":
		return e.usage("%s", prUsage)
	case yes && !post:
		return fmt.Errorf("--yes confirms --post (%s pr %s %s --post --yes)", e.Prog, args[0], sub)
	}
	post = post && !dry
	r, err := e.task(args[0])
	if err != nil {
		return err
	}
	ctx := context.Background()
	switch args[1] {
	case "sync":
		if err := e.prSync(ctx, r); err != nil {
			return err
		}
		p, _ := e.st.PRs(r.NoteDir)
		n := 0
		for _, pr := range p.PRs {
			n += len(pr.Comments)
		}
		stale := ""
		if p.Stale {
			stale = ", stale: gh failed"
		}
		e.info(fmt.Sprintf("%s: PR state refreshed (%d comments%s)", r.ID, n, stale))
		return nil
	case "comments":
		return e.prComments(ctx, r, send)
	case "drafts":
		return e.prDrafts(ctx, r, post, yes)
	case "body":
		return e.prBody(ctx, r, post, yes)
	}
	return fmt.Errorf("%s pr: unknown command '%s'", e.Prog, args[1])
}

// prSync refreshes .task/pr.json; when gh fails (no VPN…) the last good file stays, marked stale. The front matter
// lists every PR the task had. Ported from pr_sync (dotfiles task/cycle.sh).
func (e *env) prSync(ctx context.Context, r store.Ref) error {
	rv := lifeReviews(e)
	ok := true
	prs := []model.PR{}
	for _, n := range store.Repos(r.Dir) {
		pr, found, err := rv.Review(ctx, r.Dir+"/"+n)
		if err != nil {
			ok = false
			continue
		}
		if !found {
			continue
		}
		pr.Repo = n
		prs = append(prs, pr)
	}
	if !ok {
		if had, err := e.st.MarkPRsStale(r.NoteDir); had || err != nil {
			return err
		}
	}
	if err := e.st.WritePRs(r.NoteDir, model.PRs{PRs: prs, Fetched: host.Now().Unix(), Stale: !ok}); err != nil {
		return err
	}
	var urls []string
	for _, p := range prs {
		if p.URL != "" {
			urls = append(urls, p.URL)
		}
	}
	if len(urls) > 0 {
		if err := e.st.EditNote(r.Note, func(t string) string { return memory.AddToList(t, "prs", true, urls...) }); err != nil {
			return err
		}
	}
	e.refresh(r)
	return nil
}

// prNewComments are the comments from others not sent to the implementer yet. Ported from pr_new_comments.
func (e *env) prNewComments(r store.Ref) []model.Comment {
	p, _ := e.st.PRs(r.NoteDir)
	seen := map[string]bool{}
	for _, i := range store.PRSeen(r.NoteDir) {
		seen[i] = true
	}
	var out []model.Comment
	for _, pr := range p.PRs {
		for _, c := range pr.Comments {
			if c.Author != pr.Me && !seen[c.ID] {
				c.Repo, c.Number = pr.Repo, pr.Number
				out = append(out, c)
			}
		}
	}
	return out
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// prComments prints the new comments as the implementer's input (triage); send prompts it and marks them sent.
// Ported from pr_comments (dotfiles task/cycle.sh).
func (e *env) prComments(ctx context.Context, r store.Ref, send bool) error {
	cs := e.prNewComments(r)
	if len(cs) == 0 {
		fmt.Fprintln(e.out, "no new PR comments")
		return nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "New review comments on the pull request of task %s (round input). Triage each one: a question → "+
		"write the answer as a draft in .task/drafts/reply-<id>.md (the user posts it with d); a change request → note "+
		"it in TASK.md and run %s ready . build --note \"PR round: <summary>\"; a disagreement → write it in TASK.md "+
		"Next step for the user. Do not post anything yourself.", r.ID, e.Prog)
	ids := make([]string, 0, len(cs))
	for _, c := range cs {
		at := ""
		if c.Path != "" {
			at = " " + c.Path + ":"
			if c.Line != 0 {
				at += strconv.Itoa(c.Line)
			}
		}
		fmt.Fprintf(&b, "\n- [%s] %s on %s#%d%s: %s", c.ID, c.Author, c.Repo, c.Number, at,
			firstRunes(strings.ReplaceAll(c.Body, "\n", " "), 400))
		ids = append(ids, c.ID)
	}
	msg := b.String()
	if !send {
		fmt.Fprintln(e.out, msg)
		return nil
	}
	text, _ := store.ReadNote(r.Note)
	name := agent.TaskName(r.ID, memory.FrontMatter(text, "ticket"), model.RoleImplementer)
	m := e.muxOf(e.errw)
	if _, ok, err := m.Agent(ctx, name); err != nil || !ok {
		return fmt.Errorf("no implementer running (%s agent %s implementer)", e.Prog, r.ID)
	}
	if err := m.Prompt(ctx, name, msg); err != nil {
		return fmt.Errorf("could not reach %s", name)
	}
	if err := e.st.AddPRSeen(r.NoteDir, ids); err != nil {
		return err
	}
	e.logTask(r, fmt.Sprintf("PR round: %d new comments sent to %s", len(cs), name))
	fmt.Fprintf(e.out, "sent %d comments to %s\n", len(cs), name)
	return nil
}

// prDrafts lists the drafts; post posts the replies and asks the commenters for a review again (only with yes or
// the user's yes on a terminal: this writes to GitHub); the nudge is copied, never posted.
// Ported from pr_drafts (dotfiles task/cycle.sh).
func (e *env) prDrafts(ctx context.Context, r store.Ref, post, yes bool) error {
	replies, nudge := store.DraftFiles(r.NoteDir)
	if !post {
		lines, _, _ := store.Drafts(r.NoteDir)
		if len(lines) == 0 {
			fmt.Fprintln(e.out, "no drafts")
		}
		for _, l := range lines {
			fmt.Fprintln(e.out, l)
		}
		return nil
	}
	if !yes {
		if !life.TTY() {
			return errors.New("posting to GitHub needs the user's confirmation (--yes or the d key)")
		}
		if !e.outwardAsk(fmt.Sprintf("post %d replies and re-request review?", len(replies))) {
			fmt.Fprintln(e.out, "nothing posted")
			return nil
		}
	}
	p, _ := e.st.PRs(r.NoteDir)
	byID := map[string]model.Comment{}
	for _, pr := range p.PRs {
		for _, c := range pr.Comments {
			if _, dup := byID[c.ID]; !dup {
				c.Repo, c.Number = pr.Repo, pr.Number
				byID[c.ID] = c
			}
		}
	}
	rv := lifeReviews(e)
	now := host.Now()
	posted := 0
	who := map[string]bool{} // "repo#n reviewer"
	for _, d := range replies {
		c, ok := byID[d.ID]
		if !ok {
			fmt.Fprintf(e.out, "skipped %s: not in the PR comments\n", d.ID)
			continue
		}
		if err := rv.Reply(ctx, r.Dir+"/"+c.Repo, c.Number, c, d.Text); err != nil {
			fmt.Fprintf(e.out, "failed: %s\n", d.ID)
			continue
		}
		who[fmt.Sprintf("%s#%d %s", c.Repo, c.Number, c.Author)] = true
		if err := store.SendDraft(d, now); err != nil {
			e.warn(err.Error())
		}
		posted++
	}
	if posted > 0 {
		e.prPosted(ctx, r, who, now)
	}
	if nudge != nil {
		if err := life.Clip(nudge.Text); err != nil {
			e.warn("nudge not copied: " + err.Error())
		} else if err := store.SendDraft(*nudge, now); err == nil {
			fmt.Fprintln(e.out, "nudge copied to the clipboard (send it yourself)")
		}
	}
	fmt.Fprintf(e.out, "posted %d replies\n", posted)
	return nil
}

// prPosted asks each PR's commenters for a review again, writes pr-posted.json and the Log line.
func (e *env) prPosted(ctx context.Context, r store.Ref, who map[string]bool, now time.Time) {
	lines := make([]string, 0, len(who))
	for l := range who {
		lines = append(lines, l)
	}
	sort.Strings(lines)
	rv := lifeReviews(e)
	p := store.Posted{At: now.Unix()}
	all := map[string]bool{}
	for _, l := range lines {
		pr, rev, _ := strings.Cut(l, " ")
		repo, num, _ := strings.Cut(pr, "#")
		n, _ := strconv.Atoi(num)
		_ = rv.RequestReview(ctx, r.Dir+"/"+repo, n, rev)
		if k := len(p.PRs); k > 0 && p.PRs[k-1].PR == pr {
			p.PRs[k-1].Reviewers = append(p.PRs[k-1].Reviewers, rev)
		} else {
			p.PRs = append(p.PRs, store.PostedPR{PR: pr, Reviewers: []string{rev}})
		}
		all[rev] = true
	}
	for v := range all {
		p.Reviewers = append(p.Reviewers, v)
	}
	sort.Strings(p.Reviewers)
	first, _, _ := strings.Cut(lines[0], " ")
	p.Repo, _, _ = strings.Cut(first, "#")
	_, num, _ := strings.Cut(first, "#")
	p.Number, _ = strconv.Atoi(num)
	if err := e.st.WritePosted(r.NoteDir, p); err != nil {
		e.warn(err.Error())
	}
	e.logTask(r, fmt.Sprintf("PR round: %d replies posted, review re-requested (%s)", len(lines), strings.Join(lines, ";")))
}

// prNudgeCheck drafts a nudge when TASK_NUDGE_HOURS (24) working hours passed since the last post with no new
// comment. Ported from pr_nudge_check (dotfiles task/cycle.sh).
func (e *env) prNudgeCheck(r store.Ref) {
	if !store.NudgePending(r.NoteDir) {
		return
	}
	p, ok := store.ReadPosted(r.NoteDir)
	if !ok {
		return
	}
	hours := 24
	if h, err := strconv.Atoi(host.Getenv("TASK_NUDGE_HOURS")); err == nil {
		hours = h
	}
	if cycle.WorkHours(time.Unix(p.At, 0), host.Now()) < hours {
		return
	}
	for _, c := range e.prNewComments(r) {
		if t, err := time.Parse(time.RFC3339, c.At); err == nil && t.Unix() > p.At {
			return
		}
	}
	on := fmt.Sprintf("%s#%d", p.Repo, p.Number)
	if len(p.PRs) > 0 {
		var prs []string
		for _, x := range p.PRs {
			prs = append(prs, x.PR)
		}
		on = strings.Join(prs, ", ")
	}
	at := make([]string, len(p.Reviewers))
	for i, v := range p.Reviewers {
		at[i] = "@" + v
	}
	text := fmt.Sprintf("Hi %s, a gentle reminder: I answered your comments on %s. Could you take another look when you "+
		"have a moment? Thanks!", strings.Join(at, " "), on)
	if err := store.WriteNudge(r.NoteDir, text); err != nil {
		e.warn(err.Error())
		return
	}
	e.logTask(r, fmt.Sprintf("PR round: no answer for %d working hours; nudge drafted (d copies it)", hours))
}

var blankRun = regexp.MustCompile(`\n(\s*\n)+`)

// prBodyText is the PR description: the title, the line that links the ticket, the Context section and the change
// map as Mermaid. Ported from cmd_pr_body (dotfiles task/cycle.sh).
func (e *env) prBodyText(r store.Ref) (string, error) {
	text, err := store.ReadNote(r.Note)
	if err != nil {
		return "", err
	}
	title := memory.FrontMatter(text, "upstream_title")
	if title == "" {
		title = memory.FrontMatter(text, "title")
	}
	ticket, closes := memory.FrontMatter(text, "ticket"), ""
	switch {
	case strings.Contains(ticket, "/") && strings.Contains(ticket, "#"):
		closes = "Closes " + ticket + "\n\n" // GitHub closes the issue when the PR merges
	case e.space(e.spaceAt(r.Dir)) == "work" && regexp.MustCompile(`^[0-9]+$`).MatchString(ticket):
		closes = "AB#" + ticket + "\n\n" // Azure Boards links the PR
	}
	var ctxLines []string
	in := false
	for _, l := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(l, "## Context"):
			in = true
		case strings.HasPrefix(l, "## "):
			in = false
		case in:
			ctxLines = append(ctxLines, l)
		}
	}
	context := strings.TrimRight(blankRun.ReplaceAllString(strings.Join(ctxLines, "\n"), "\n\n"), "\n")
	m, _ := e.st.Map(r.NoteDir)
	return fmt.Sprintf("## %s\n\n%s%s\n\n## Change map\n\n`A --> B`: A depends on B.\n\n```mermaid\n%s\n```\n",
		title, closes, context, strings.TrimRight(m.Mermaid(), "\n")), nil
}

// prBody prints the description; post replaces it on each PR of the task (after the user's yes).
func (e *env) prBody(ctx context.Context, r store.Ref, post, yes bool) error {
	body, err := e.prBodyText(r)
	if err != nil {
		return err
	}
	if !post {
		fmt.Fprint(e.out, body)
		return nil
	}
	if !yes {
		if !life.TTY() {
			return errors.New("posting to GitHub needs the user's confirmation (--yes)")
		}
		fmt.Fprint(e.out, body)
		if !e.outwardAsk("replace the PR description with this?") {
			e.info("nothing posted")
			return nil
		}
	}
	rv := lifeReviews(e)
	for _, n := range store.Repos(r.Dir) {
		k, err := rv.EditBody(ctx, r.Dir+"/"+n, strings.TrimRight(body, "\n"))
		if err != nil {
			e.warn(err.Error())
			continue
		}
		if k > 0 {
			e.info(fmt.Sprintf("PR description updated: %s#%d", n, k))
		}
	}
	return nil
}

// cycleTickStep is the ship tick of baton watch (which checked the TTL and holds .task/pr.sync.lock): the PR sync
// when asked, then the nudge. Ported from cycle_tick_step (dotfiles task/cycle.sh).
func (e *env) cycleTickStep(ctx context.Context, id string, sync bool) error {
	r, err := e.task(id)
	if err != nil {
		return fmt.Errorf("no task %s", id)
	}
	if sync {
		_ = e.prSync(ctx, r)
	}
	e.prNudgeCheck(r)
	return nil
}

func runCycleTick(args []string, out, errw io.Writer) error {
	e, err := newEnv(out, errw)
	if err != nil {
		return err
	}
	if len(args) == 0 {
		return e.usage("__cycle-tick <id> [--sync]")
	}
	return e.cycleTickStep(context.Background(), args[0], at(args, 1) == "--sync")
}
