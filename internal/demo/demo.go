// Package demo stands in for herdr with made-up projects and agents whose states
// drift over time, for screenshots and for trying the graph without herdr.
package demo

import (
	"context"
	"math/rand/v2"
	"strings"
	"sync"

	"github.com/swmcc/herdr-graph/internal/herdr"
)

type space struct{ id, name, icon, folder string }

var spaces = []space{
	{"w1", "Acme Shop", "", "acme-shop"},
	{"w2", "Acme API", "", "acme-api"},
	{"w3", "Docs", "", "docs"},
	{"w4", "Infra", "", "infra"},
	{"w5", "Mobile", "", "mobile"},
	{"w6", "Blog", "", "blog"},
	{"w7", "MCP Tools", "", "mcp-tools"},
	{"w8", "Notes", "", "notes"},
}

var seed = []struct{ pane, status, title string }{
	{"w1:p1", "working", "Fix checkout totals rounding"},
	{"w1:p2", "blocked", "Checkout tax for EU orders"},
	{"w2:p1", "idle", "Rate limit the orders API"},
	{"w2:p2", "blocked", "claude --resume 7bddce49"},
	{"w3:p1", "working", "Write the orders API guide"},
	{"w4:p1", "blocked", "claude --resume 4fd739d3"},
	{"w4:p2", "idle", "Terraform plan for staging"},
	{"w5:p1", "idle", "Push notifications for orders"},
	{"w6:p1", "idle", "Draft the MCP article"},
	{"w7:p1", "working", "MCP server for orders"},
	{"w8:p1", "idle", "Claude Code"},
}

// Herdr is a fake herdr. It is safe for concurrent use.
type Herdr struct {
	mu     sync.Mutex
	agents []herdr.Agent
	rnd    *rand.Rand
}

func New() *Herdr {
	h := &Herdr{rnd: rand.New(rand.NewPCG(1, 2))}
	for _, s := range seed {
		ws, _, _ := strings.Cut(s.pane, ":")
		h.agents = append(h.agents, herdr.Agent{
			Agent: "claude", Status: s.status, PaneID: s.pane, WorkspaceID: ws,
			Cwd: "/home/dev/Code/" + folder(ws), Title: s.title,
		})
	}
	h.agents[0].Focused = true
	return h
}

func folder(ws string) string {
	for _, s := range spaces {
		if s.id == ws {
			return s.folder
		}
	}
	return ws
}

// ListAgents returns the agents, now and then moving one to a new state.
func (h *Herdr) ListAgents(context.Context) ([]herdr.Agent, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.rnd.IntN(4) == 0 {
		a := &h.agents[h.rnd.IntN(len(h.agents))]
		switch a.Status {
		case "idle":
			a.Status = "working"
		case "working":
			a.Status = []string{"idle", "idle", "blocked"}[h.rnd.IntN(3)]
		}
	}
	return append([]herdr.Agent(nil), h.agents...), nil
}

func (h *Herdr) ListWorkspaces(context.Context) ([]herdr.Workspace, error) {
	out := make([]herdr.Workspace, 0, len(spaces))
	for _, s := range spaces {
		w := herdr.Workspace{ID: s.id, Label: s.name}
		w.Tokens.Label = s.icon + " " + s.name
		out = append(out, w)
	}
	return out, nil
}

// Focus moves focus to the pane, and answers a blocked agent so it gets back to work.
func (h *Herdr) Focus(_ context.Context, pane string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i := range h.agents {
		a := &h.agents[i]
		a.Focused = a.PaneID == pane
		if a.Focused && a.Status == "blocked" {
			a.Status = "working"
		}
	}
	return nil
}
