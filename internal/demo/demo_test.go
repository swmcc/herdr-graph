package demo

import (
	"context"
	"testing"
	"time"

	"github.com/swmcc/herdr-graph/internal/graph"
)

func TestDemoBuildsAGraph(t *testing.T) {
	h := New()
	ctx := context.Background()
	agents, _ := h.ListAgents(ctx)
	ws, _ := h.ListWorkspaces(ctx)
	spaces := map[string]graph.Space{}
	for _, w := range ws {
		if w.Icon() == "" {
			t.Errorf("%s has no icon", w.Label)
		}
		spaces[w.ID] = graph.Space{Name: w.Label, Icon: w.Icon()}
	}
	tr := graph.NewTracker()
	tr.Update(time.Now(), agents, spaces)

	topics := 0
	for _, n := range tr.Graph().Nodes {
		if n.Type == "topic" {
			topics++
		}
	}
	if topics < 3 {
		t.Errorf("only %d topics; the demo should show them off", topics)
	}
}

func TestFocusAnswersBlockedAgent(t *testing.T) {
	h := New()
	if err := h.Focus(context.Background(), "w1:p2"); err != nil {
		t.Fatal(err)
	}
	for _, a := range h.agents {
		if a.PaneID == "w1:p2" && (!a.Focused || a.Status != "working") {
			t.Errorf("focused blocked agent: %+v", a)
		}
		if a.PaneID == "w1:p1" && a.Focused {
			t.Error("focus didn't move off w1:p1")
		}
	}
}
