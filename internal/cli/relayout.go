package cli

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
)

// relayout moves an existing epic to the current layout: the plan, then (apply) the parks and moves. It backs
// `doctor relayout` and `epic relayout`. Ported from epic_relayout (dotfiles task/layout.sh).
func (e *env) relayout(out io.Writer, epic string, apply bool) error {
	_, id, ok := e.st.Epic(epic)
	if !ok {
		return fmt.Errorf("no epic %s", epic)
	}
	ctx := context.Background()
	s := e.screenOf()
	ep := e.epicOf(id)
	plan, err := s.RelayoutPlan(ctx, ep)
	if err != nil {
		return fmt.Errorf("%w: the multiplexer is not running (%v)", errNotOnScreen, err)
	}
	mode := s.Mode(ctx)
	if !s.Mux.Groups(ctx) && mode == "tabs" {
		mode += " (this multiplexer has no workspace groups: tab layout)"
	}
	fmt.Fprintf(out, "layout: %s\n", mode)
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	for _, m := range plan {
		fmt.Fprintf(tw, "%s\t%s\t%s\n", m.Action, m.ID, m.Detail)
	}
	_ = tw.Flush()
	if !apply {
		e.info(fmt.Sprintf("Dry run. Apply with: %s doctor relayout %s --apply (never closes a working or blocked agent)", e.Prog, id))
		return nil
	}
	return s.Relayout(ctx, ep, plan)
}
