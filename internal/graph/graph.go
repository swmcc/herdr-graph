// Package graph turns herdr's agent list into projects, agents and shared topics,
// and remembers what herdr doesn't: when each agent changed state, when you last
// looked at it, and which agents have finished since you last did.
package graph

import (
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/swmcc/herdr-graph/internal/herdr"
)

// Agent states. herdr reports working, idle and blocked; done is ours: an agent
// that went from working to idle and that you haven't looked at yet.
const (
	Working = "working"
	Idle    = "idle"
	Blocked = "blocked"
	Done    = "done"
)

type Node struct {
	ID         string `json:"id"`
	Type       string `json:"type"` // project, agent or topic
	Label      string `json:"label"`
	Icon       string `json:"icon,omitempty"` // Nerd Font glyph for a project's Space
	Pane       string `json:"pane,omitempty"`
	Project    string `json:"project,omitempty"`
	Task       string `json:"task,omitempty"`
	Status     string `json:"status,omitempty"`
	Since      int64  `json:"since,omitempty"`       // unix ms the status started
	LastViewed int64  `json:"last_viewed,omitempty"` // unix ms you last focused it
	Focused    bool   `json:"focused,omitempty"`
}

type Edge struct {
	Source string `json:"source"`
	Target string `json:"target"`
	Kind   string `json:"kind"` // owns, about or related
}

type Graph struct {
	Nodes []Node `json:"nodes"`
	Edges []Edge `json:"edges"`
}

type entry struct {
	agent      herdr.Agent
	status     string
	since      time.Time
	lastViewed time.Time
}

// Tracker keeps state between polls. It is safe for concurrent use.
type Tracker struct {
	mu      sync.Mutex
	entries map[string]*entry
	spaces  map[string]Space // by workspace ID
}

// Space is a herdr workspace as you named it, with its icon if a plugin set one.
type Space struct {
	Name string
	Icon string
}

func NewTracker() *Tracker { return &Tracker{entries: map[string]*entry{}} }

// Update records a fresh agent list taken at now. spaces is keyed by workspace ID;
// nil keeps the Spaces from the last update.
func (t *Tracker) Update(now time.Time, agents []herdr.Agent, spaces map[string]Space) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if spaces != nil {
		t.spaces = spaces
	}
	seen := map[string]bool{}
	for _, a := range agents {
		seen[a.PaneID] = true
		raw := normalise(a.Status)
		e, ok := t.entries[a.PaneID]
		if !ok {
			e = &entry{status: raw, since: now}
			t.entries[a.PaneID] = e
		} else {
			next := raw
			if raw == Idle && (e.agent.Status == Working || e.status == Done) {
				next = Done
			}
			if next != e.status {
				e.status, e.since = next, now
			}
		}
		if a.Focused {
			e.lastViewed = now
			if e.status == Done {
				e.status, e.since = Idle, now
			}
		}
		e.agent = a
	}
	for pane := range t.entries {
		if !seen[pane] {
			delete(t.entries, pane)
		}
	}
}

func normalise(s string) string {
	switch s {
	case Working, Blocked:
		return s
	}
	return Idle
}

// Graph builds the current graph, sorted so equal states give equal output.
func (t *Tracker) Graph() Graph {
	t.mu.Lock()
	defer t.mu.Unlock()

	panes := make([]string, 0, len(t.entries))
	for p := range t.entries {
		panes = append(panes, p)
	}
	sort.Strings(panes)

	g := Graph{Nodes: []Node{}, Edges: []Edge{}}
	folders := map[string]string{} // project node ID -> folder name, for spotting related projects
	titles := map[string]string{}
	for _, p := range panes {
		e := t.entries[p]
		pid, project, icon := t.project(e.agent)
		task, resumed := cleanTask(e.agent.Title)
		id := "a:" + p
		if _, ok := folders[pid]; !ok {
			folders[pid] = filepath.Base(e.agent.Cwd)
			g.Nodes = append(g.Nodes, Node{ID: pid, Type: "project", Label: project, Icon: icon})
		}
		label := task
		if label == "" {
			label = p
		}
		g.Nodes = append(g.Nodes, Node{
			ID: id, Type: "agent", Label: truncate(label, 28), Pane: p, Project: project,
			Task: task, Status: e.status, Since: e.since.UnixMilli(), LastViewed: ms(e.lastViewed), Focused: e.agent.Focused,
		})
		g.Edges = append(g.Edges, Edge{Source: pid, Target: id, Kind: "owns"})
		if resumed {
			titles[id] = resumedTopic
		} else {
			titles[id] = task
		}
	}

	topics := Topics(titles)
	names := map[string]bool{}
	for _, id := range sortedKeys(topics) {
		for _, topic := range topics[id] {
			if !names[topic] {
				names[topic] = true
				g.Nodes = append(g.Nodes, Node{ID: "t:" + topic, Type: "topic", Label: "#" + topic})
			}
			g.Edges = append(g.Edges, Edge{Source: id, Target: "t:" + topic, Kind: "about"})
		}
	}

	list := sortedKeys(folders)
	for i, a := range list {
		for _, b := range list[i+1:] {
			if related(folders[a], folders[b]) {
				g.Edges = append(g.Edges, Edge{Source: a, Target: b, Kind: "related"})
			}
		}
	}
	return g
}

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

// project returns the node ID, name and icon for an agent's project: its herdr
// Space, named as you named it, or its folder when the Space has no name.
func (t *Tracker) project(a herdr.Agent) (id, name, icon string) {
	id = "p:" + a.WorkspaceID
	if a.WorkspaceID == "" {
		id = "p:" + a.Cwd
	}
	sp := t.spaces[a.WorkspaceID]
	switch {
	case sp.Name != "":
		return id, sp.Name, sp.Icon
	case a.Cwd != "":
		return id, filepath.Base(a.Cwd), sp.Icon
	}
	return id, a.WorkspaceID, sp.Icon
}

var resumeRe = regexp.MustCompile(`^claude --resume\b`)

// cleanTask turns a terminal title into something worth showing. Titles that only
// name the tool say nothing about the task, so they come back empty.
func cleanTask(title string) (task string, resumed bool) {
	title = strings.TrimSpace(title)
	if resumeRe.MatchString(title) {
		return "Resumed session", true
	}
	switch strings.ToLower(title) {
	case "", "claude code", "claude", "codex", "opencode":
		return "", false
	}
	return title, false
}

// related links projects where one name is the other plus a suffix, like
// swanson and swanson-web.
func related(a, b string) bool {
	if len(a) > len(b) {
		a, b = b, a
	}
	return strings.HasPrefix(b, a) && len(b) > len(a) && strings.ContainsRune("-._", rune(b[len(a)]))
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
