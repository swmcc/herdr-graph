// Package server polls herdr, serves the graph page and streams changes to it.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/swmcc/herdr-graph/internal/graph"
	"github.com/swmcc/herdr-graph/internal/herdr"
)

// Herdr is the part of the herdr client the server needs.
type Herdr interface {
	ListAgents(ctx context.Context) ([]herdr.Agent, error)
	ListWorkspaces(ctx context.Context) ([]herdr.Workspace, error)
	Focus(ctx context.Context, pane string) error
}

type Server struct {
	Herdr   Herdr
	Tracker *graph.Tracker
	Web     fs.FS
	Poll    time.Duration // how often to read herdr's agent list
	Idle    time.Duration // exit after this long with no page open
	Now     func() time.Time
	Font    string // a Nerd Font file to serve for Space icons, or ""

	mu         sync.Mutex
	clients    map[chan []byte]struct{}
	lastActive time.Time
	latest     []byte
}

// HealthReply is what /api/health answers, so `open` can tell this server from
// another app on the same port.
const HealthReply = "herdr-graph ok"

var paneRe = regexp.MustCompile(`^w[0-9A-Za-z]+:p[0-9]+$`)

// Handler serves the page, the graph JSON, the event stream and the focus endpoint.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(s.Web))
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(HealthReply)) })
	mux.HandleFunc("GET /api/graph", s.graph)
	mux.HandleFunc("GET /api/events", s.events)
	mux.HandleFunc("POST /api/focus", s.focus)
	mux.HandleFunc("GET /font", s.font)
	return localOnly(mux)
}

// localOnly refuses requests that don't name a loopback host, which stops DNS
// rebinding, and cross-site writes, which stops other pages focusing your agents.
func localOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r.Host) {
			http.Error(w, "herdr-graph only answers on localhost", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != "" {
				u, err := url.Parse(o)
				if err != nil || !isLoopback(u.Host) {
					http.Error(w, "cross-site request refused", http.StatusForbidden)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = hostport
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// font serves the Nerd Font the Space icons need, because browsers such as Safari
// won't use fonts you installed yourself.
func (s *Server) font(w http.ResponseWriter, r *http.Request) {
	if s.Font == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "font/ttf")
	w.Header().Set("Cache-Control", "max-age=86400")
	http.ServeFile(w, r, s.Font)
}

func (s *Server) graph(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(s.Tracker.Graph())
}

func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")

	ch := make(chan []byte, 4)
	s.mu.Lock()
	if s.clients == nil {
		s.clients = map[chan []byte]struct{}{}
	}
	s.clients[ch] = struct{}{}
	first := s.latest
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.clients, ch)
		s.lastActive = s.now()
		s.mu.Unlock()
	}()

	if first == nil {
		first, _ = json.Marshal(s.Tracker.Graph())
	}
	writeEvent(w, first)
	flusher.Flush()

	keepalive := time.NewTicker(15 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			writeEvent(w, msg)
			flusher.Flush()
		case <-keepalive.C:
			w.Write([]byte(": keepalive\n\n"))
			flusher.Flush()
		}
	}
}

func writeEvent(w http.ResponseWriter, data []byte) {
	w.Write([]byte("event: graph\ndata: "))
	w.Write(data)
	w.Write([]byte("\n\n"))
}

func (s *Server) focus(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		http.Error(w, "send JSON", http.StatusUnsupportedMediaType)
		return
	}
	var body struct {
		Pane string `json:"pane"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil || !paneRe.MatchString(body.Pane) {
		http.Error(w, "send a pane ID like w1:p2", http.StatusBadRequest)
		return
	}
	if err := s.Herdr.Focus(r.Context(), body.Pane); err != nil {
		log.Printf("focus %s: %v", body.Pane, err)
		http.Error(w, "herdr couldn't focus that agent", http.StatusBadGateway)
		return
	}
	s.Refresh(r.Context())
	w.WriteHeader(http.StatusNoContent)
}

// Refresh reads herdr once and pushes the graph to open pages if it changed.
func (s *Server) Refresh(ctx context.Context) {
	agents, err := s.Herdr.ListAgents(ctx)
	if err != nil {
		log.Printf("listing agents: %v", err)
		return
	}
	var spaces map[string]graph.Space
	if ws, err := s.Herdr.ListWorkspaces(ctx); err != nil {
		log.Printf("listing workspaces: %v", err) // keep the names we had
	} else {
		spaces = make(map[string]graph.Space, len(ws))
		for _, w := range ws {
			spaces[w.ID] = graph.Space{Name: w.Label, Icon: w.Icon()}
		}
	}
	s.Tracker.Update(s.now(), agents, spaces)
	data, err := json.Marshal(s.Tracker.Graph())
	if err != nil {
		log.Printf("encoding graph: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes.Equal(data, s.latest) {
		return
	}
	s.latest = data
	for ch := range s.clients {
		select {
		case ch <- data:
		default: // a slow page catches up on the next change
		}
	}
}

// Run serves on ln until ctx ends or no page has been open for s.Idle.
func (s *Server) Run(ctx context.Context, ln net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	s.lastActive = s.now()
	s.mu.Unlock()

	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() {
		ticker := time.NewTicker(s.Poll)
		defer ticker.Stop()
		for {
			s.Refresh(ctx)
			if s.idleFor() > s.Idle {
				log.Printf("no page open for %s, exiting", s.Idle)
				cancel()
			}
			select {
			case <-ctx.Done():
				shutdown, done := context.WithTimeout(context.Background(), 2*time.Second)
				defer done()
				srv.Shutdown(shutdown)
				return
			case <-ticker.C:
			}
		}
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) idleFor() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.clients) > 0 {
		return 0
	}
	return s.now().Sub(s.lastActive)
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}
