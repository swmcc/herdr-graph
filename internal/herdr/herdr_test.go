package herdr

import (
	"context"
	"errors"
	"os"
	"reflect"
	"testing"
)

func TestParseAgentList(t *testing.T) {
	raw, err := os.ReadFile("testdata/agent_list.json")
	if err != nil {
		t.Fatal(err)
	}
	agents, err := ParseAgentList(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 3 {
		t.Fatalf("got %d agents, want 3", len(agents))
	}
	want := Agent{
		Agent: "claude", Status: "working", Cwd: "/home/dev/Code/acme-shop", Focused: true,
		PaneID: "w1:p1", TabID: "w1:t1", WorkspaceID: "w1", Title: "Fix checkout totals", Seq: 1323,
	}
	if !reflect.DeepEqual(agents[0], want) {
		t.Errorf("first agent\n got %+v\nwant %+v", agents[0], want)
	}
}

func TestParseAgentListError(t *testing.T) {
	_, err := ParseAgentList([]byte(`{"error":{"message":"server not running"}}`))
	if err == nil || err.Error() != "herdr: server not running" {
		t.Fatalf("got %v", err)
	}
	if _, err := ParseAgentList([]byte(`not json`)); err == nil {
		t.Fatal("want an error for bad JSON")
	}
}

func TestFocusPassesPaneAsArgument(t *testing.T) {
	var got []string
	c := &Client{Bin: "herdr", Run: func(_ context.Context, name string, args ...string) ([]byte, error) {
		got = append([]string{name}, args...)
		return nil, nil
	}}
	if err := c.Focus(context.Background(), "w2:p3"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"herdr", "agent", "focus", "w2:p3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestListWorkspaces(t *testing.T) {
	c := &Client{Bin: "herdr", Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if want := []string{"workspace", "list"}; !reflect.DeepEqual(args, want) {
			t.Errorf("args %v", args)
		}
		return []byte(`{"result":{"type":"workspace_list","workspaces":[{"workspace_id":"wE","label":"Gollum","number":15}]}}`), nil
	}}
	got, err := c.ListWorkspaces(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "wE" || got[0].Label != "Gollum" {
		t.Errorf("got %+v", got)
	}
}

func TestWorkspaceIcon(t *testing.T) {
	ws := func(label, token string) Workspace {
		w := Workspace{Label: label}
		w.Tokens.Label = token
		return w
	}
	cases := []struct {
		w    Workspace
		want string
	}{
		{ws("Gollum", "\U000F0C2E Gollum"), "\U000F0C2E"},
		{ws("Gollum", ""), ""},
		{ws("Gollum", "Gollum"), ""},
		{ws("Gollum", "renamed Gollum"), ""}, // a word, not an icon
		{ws("Gollum", "x Other"), ""},
	}
	for _, c := range cases {
		if got := c.w.Icon(); got != c.want {
			t.Errorf("Icon(%q) = %q, want %q", c.w.Tokens.Label, got, c.want)
		}
	}
}

func TestListAgentsReturnsRunError(t *testing.T) {
	boom := errors.New("boom")
	c := &Client{Bin: "herdr", Run: func(context.Context, string, ...string) ([]byte, error) { return nil, boom }}
	if _, err := c.ListAgents(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
}
