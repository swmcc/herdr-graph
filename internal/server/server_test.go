package server

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/swmcc/herdr-graph/internal/graph"
	"github.com/swmcc/herdr-graph/internal/herdr"
)

type fakeHerdr struct {
	agents  []herdr.Agent
	focused []string
}

func (f *fakeHerdr) ListAgents(context.Context) ([]herdr.Agent, error) { return f.agents, nil }
func (f *fakeHerdr) ListWorkspaces(context.Context) ([]herdr.Workspace, error) {
	return []herdr.Workspace{{ID: "w1", Label: "Acme Shop"}}, nil
}
func (f *fakeHerdr) Focus(_ context.Context, pane string) error {
	f.focused = append(f.focused, pane)
	return nil
}

func newServer(f *fakeHerdr) *Server {
	return &Server{
		Herdr: f, Tracker: graph.NewTracker(), Poll: time.Second, Idle: time.Minute,
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>Herdr Graph</title>")}},
	}
}

func do(t *testing.T, h http.Handler, method, host, target, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = host
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRefusesNonLoopbackHost(t *testing.T) {
	h := newServer(&fakeHerdr{}).Handler()
	for host, want := range map[string]int{
		"127.0.0.1:7777":    http.StatusOK,
		"localhost:7777":    http.StatusOK,
		"[::1]:7777":        http.StatusOK,
		"evil.example:7777": http.StatusForbidden,
		"10.0.0.5:7777":     http.StatusForbidden,
	} {
		if got := do(t, h, "GET", host, "/api/health", "", nil).Code; got != want {
			t.Errorf("host %s: got %d, want %d", host, got, want)
		}
	}
}

func TestFocus(t *testing.T) {
	f := &fakeHerdr{}
	h := newServer(f).Handler()
	json := map[string]string{"Content-Type": "application/json", "Origin": "http://127.0.0.1:7777"}

	if rec := do(t, h, "POST", "127.0.0.1:7777", "/api/focus", `{"pane":"wY:p3"}`, json); rec.Code != http.StatusNoContent {
		t.Fatalf("valid focus: %d %s", rec.Code, rec.Body)
	}
	if len(f.focused) != 1 || f.focused[0] != "wY:p3" {
		t.Fatalf("focused %v", f.focused)
	}

	cases := []struct {
		name    string
		body    string
		headers map[string]string
		want    int
	}{
		{"bad pane", `{"pane":"wY:p3; rm -rf /"}`, json, http.StatusBadRequest},
		{"flag as pane", `{"pane":"--help"}`, json, http.StatusBadRequest},
		{"form post", `pane=wY:p3`, map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, http.StatusUnsupportedMediaType},
		{"other site", `{"pane":"wY:p3"}`, map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"}, http.StatusForbidden},
	}
	for _, c := range cases {
		if got := do(t, h, "POST", "127.0.0.1:7777", "/api/focus", c.body, c.headers).Code; got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	if len(f.focused) != 1 {
		t.Errorf("refused requests still focused: %v", f.focused)
	}
}

func TestGraphEndpoint(t *testing.T) {
	f := &fakeHerdr{agents: []herdr.Agent{{PaneID: "w1:p1", WorkspaceID: "w1", Status: "blocked", Cwd: "/c/shop", Title: "Fix totals"}}}
	s := newServer(f)
	s.Refresh(context.Background())
	rec := do(t, s.Handler(), "GET", "127.0.0.1:7777", "/api/graph", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"blocked"`) || !strings.Contains(rec.Body.String(), `"label":"Acme Shop"`) {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestEventsStreamsChanges(t *testing.T) {
	f := &fakeHerdr{agents: []herdr.Agent{{PaneID: "w1:p1", Status: "working", Cwd: "/c/shop"}}}
	s := newServer(f)
	s.Refresh(context.Background())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	r := bufio.NewReader(resp.Body)
	next := func() string {
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if strings.HasPrefix(line, "data: ") {
				return line
			}
		}
	}
	if first := next(); !strings.Contains(first, `"status":"working"`) {
		t.Fatalf("first event: %s", first)
	}
	f.agents[0].Status = "blocked"
	s.Refresh(context.Background())
	if second := next(); !strings.Contains(second, `"status":"blocked"`) {
		t.Fatalf("second event: %s", second)
	}
}

func TestFont(t *testing.T) {
	s := newServer(&fakeHerdr{})
	if got := do(t, s.Handler(), "GET", "127.0.0.1:7777", "/font", "", nil).Code; got != http.StatusNotFound {
		t.Errorf("no font: got %d", got)
	}
	path := filepath.Join(t.TempDir(), "icons.ttf")
	if err := os.WriteFile(path, []byte("ttf"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Font = path
	rec := do(t, s.Handler(), "GET", "127.0.0.1:7777", "/font", "", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "ttf" || rec.Header().Get("Content-Type") != "font/ttf" {
		t.Errorf("font: %d %q %q", rec.Code, rec.Body, rec.Header().Get("Content-Type"))
	}
}

func TestIdleCountsOnlyWithoutPages(t *testing.T) {
	now := time.Unix(1000, 0)
	s := newServer(&fakeHerdr{})
	s.Now = func() time.Time { return now }
	s.lastActive = now
	now = now.Add(2 * time.Minute)
	if got := s.idleFor(); got != 2*time.Minute {
		t.Fatalf("idle %s", got)
	}
	s.clients = map[chan []byte]struct{}{make(chan []byte): {}}
	if got := s.idleFor(); got != 0 {
		t.Fatalf("idle with a page open: %s", got)
	}
}
