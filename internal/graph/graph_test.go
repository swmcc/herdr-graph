package graph

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/swmcc/herdr-graph/internal/herdr"
)

var t0 = time.Date(2026, 12, 5, 21, 0, 0, 0, time.UTC)

func at(s int) time.Time { return t0.Add(time.Duration(s) * time.Second) }

// agent puts each pane in a workspace named after its own window, w1:p1 in w1.
func agent(pane, status, cwd, title string, focused bool) herdr.Agent {
	ws, _, _ := strings.Cut(pane, ":")
	return herdr.Agent{PaneID: pane, WorkspaceID: ws, Status: status, Cwd: cwd, Title: title, Focused: focused}
}

func node(g Graph, id string) Node {
	for _, n := range g.Nodes {
		if n.ID == id {
			return n
		}
	}
	return Node{}
}

func TestWorkingToIdleIsDoneUntilViewed(t *testing.T) {
	tr := NewTracker()
	tr.Update(at(0), []herdr.Agent{agent("w1:p1", "working", "/c/shop", "Fix totals", false)}, nil)
	tr.Update(at(10), []herdr.Agent{agent("w1:p1", "idle", "/c/shop", "Fix totals", false)}, nil)
	n := node(tr.Graph(), "a:w1:p1")
	if n.Status != Done || n.Since != at(10).UnixMilli() {
		t.Fatalf("after finishing: %+v", n)
	}

	tr.Update(at(20), []herdr.Agent{agent("w1:p1", "idle", "/c/shop", "Fix totals", false)}, nil)
	if n := node(tr.Graph(), "a:w1:p1"); n.Status != Done || n.Since != at(10).UnixMilli() {
		t.Fatalf("done should stick until viewed: %+v", n)
	}

	tr.Update(at(30), []herdr.Agent{agent("w1:p1", "idle", "/c/shop", "Fix totals", true)}, nil)
	n = node(tr.Graph(), "a:w1:p1")
	if n.Status != Idle || n.LastViewed != at(30).UnixMilli() {
		t.Fatalf("after viewing: %+v", n)
	}
}

func TestIdleFromStartIsNotDone(t *testing.T) {
	tr := NewTracker()
	tr.Update(at(0), []herdr.Agent{agent("w1:p1", "idle", "/c/shop", "", false)}, nil)
	tr.Update(at(5), []herdr.Agent{agent("w1:p1", "idle", "/c/shop", "", false)}, nil)
	if n := node(tr.Graph(), "a:w1:p1"); n.Status != Idle {
		t.Fatalf("got %+v", n)
	}
}

func TestBlockedKeepsSinceAndGoneAgentsDrop(t *testing.T) {
	tr := NewTracker()
	tr.Update(at(0), []herdr.Agent{agent("w1:p1", "blocked", "/c/shop", "", false), agent("w2:p1", "idle", "/c/api", "", false)}, nil)
	tr.Update(at(60), []herdr.Agent{agent("w1:p1", "blocked", "/c/shop", "", false)}, nil)
	g := tr.Graph()
	if n := node(g, "a:w1:p1"); n.Status != Blocked || n.Since != at(0).UnixMilli() {
		t.Fatalf("got %+v", n)
	}
	if n := node(g, "a:w2:p1"); n.ID != "" {
		t.Fatalf("closed agent still in graph: %+v", n)
	}
	if n := node(g, "p:w2"); n.ID != "" {
		t.Fatalf("empty project still in graph: %+v", n)
	}
}

func TestGraphShape(t *testing.T) {
	tr := NewTracker()
	tr.Update(at(0), []herdr.Agent{
		agent("w1:p1", "working", "/c/swanson", "Audit herdr plugins", false),
		agent("w2:p1", "idle", "/c/swanson-web", "Gmail MCP connection", false),
		agent("w3:p1", "blocked", "/c/thoughts", "MCP article", false),
		agent("w4:p1", "blocked", "/c/wott", "claude --resume 7bddce49", false),
		agent("w5:p1", "blocked", "/c/wott", "claude --resume 4fd739d3", false),
		agent("w6:p1", "idle", "/c/notes", "Claude Code", false),
	}, nil)
	g := tr.Graph()

	if n := node(g, "a:w6:p1"); n.Label != "w6:p1" || n.Task != "" {
		t.Errorf("generic title should fall back to the pane: %+v", n)
	}
	if n := node(g, "a:w4:p1"); n.Task != "Resumed session" {
		t.Errorf("resume title: %+v", n)
	}

	var about, related []Edge
	for _, e := range g.Edges {
		switch e.Kind {
		case "about":
			about = append(about, e)
		case "related":
			related = append(related, e)
		}
	}
	wantAbout := []Edge{
		{"a:w2:p1", "t:mcp", "about"},
		{"a:w3:p1", "t:mcp", "about"},
		{"a:w4:p1", "t:resumed-session", "about"},
		{"a:w5:p1", "t:resumed-session", "about"},
	}
	if !reflect.DeepEqual(about, wantAbout) {
		t.Errorf("topic edges\n got %v\nwant %v", about, wantAbout)
	}
	if want := []Edge{{"p:w1", "p:w2", "related"}}; !reflect.DeepEqual(related, want) {
		t.Errorf("related edges: got %v", related)
	}
}

func TestProjectsUseSpaceNames(t *testing.T) {
	tr := NewTracker()
	agents := []herdr.Agent{
		agent("wE:p1", "blocked", "/c/agentic-development", "", false),
		agent("wE:p2", "idle", "/c/agentic-development", "", false),
		agent("w9:p1", "idle", "/c/unnamed", "", false),
	}
	tr.Update(at(0), agents, map[string]Space{"wE": {Name: "Gollum", Icon: "\U000F0C2E"}})
	g := tr.Graph()
	if n := node(g, "p:wE"); n.Label != "Gollum" || n.Icon != "\U000F0C2E" {
		t.Errorf("named Space: %+v", n)
	}
	if n := node(g, "p:w9"); n.Label != "unnamed" {
		t.Errorf("Space without a name falls back to the folder: %+v", n)
	}
	if n := node(g, "a:wE:p2"); n.Project != "Gollum" {
		t.Errorf("agent project: %+v", n)
	}

	tr.Update(at(1), agents, nil)
	if n := node(tr.Graph(), "p:wE"); n.Label != "Gollum" {
		t.Errorf("nil spaces should keep the last names: %+v", n)
	}
}

func TestTopicsIgnoresStopwordsAndOneOffs(t *testing.T) {
	got := Topics(map[string]string{
		"a": "Fix the checkout totals",
		"b": "Fix checkout tax",
		"c": "Review the README",
	})
	want := map[string][]string{"a": {"checkout"}, "b": {"checkout"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRelated(t *testing.T) {
	cases := map[[2]string]bool{
		{"swanson", "swanson-web"}: true,
		{"herdr", "herdr-todo"}:    true,
		{"swanson", "swansonx"}:    false,
		{"bmk", "jotter"}:          false,
	}
	for in, want := range cases {
		if got := related(in[0], in[1]); got != want {
			t.Errorf("related(%q, %q) = %v", in[0], in[1], got)
		}
	}
}
