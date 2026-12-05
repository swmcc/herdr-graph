// herdr-graph shows your herdr agents as a live graph in the browser.
//
//	herdr-graph open    start the server if it isn't running, then open the page
//	herdr-graph serve   run the server in the foreground
//	herdr-graph demo    run the server with made-up agents instead of herdr
package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	herdrgraph "github.com/swmcc/herdr-graph"
	"github.com/swmcc/herdr-graph/internal/demo"
	"github.com/swmcc/herdr-graph/internal/graph"
	"github.com/swmcc/herdr-graph/internal/herdr"
	"github.com/swmcc/herdr-graph/internal/server"
)

var version = "dev"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("herdr-graph: ")
	cmd := "open"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "open":
		err = open()
	case "serve":
		err = serve(herdr.New())
	case "demo":
		err = serve(demo.New())
	case "version":
		fmt.Println(version)
	default:
		fmt.Fprintln(os.Stderr, "usage: herdr-graph [open|serve|demo|version]")
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func addr() string {
	if a := os.Getenv("HERDR_GRAPH_ADDR"); a != "" {
		return a
	}
	return "127.0.0.1:7777"
}

func serve(h server.Herdr) error {
	web, err := fs.Sub(herdrgraph.Web, "web")
	if err != nil {
		return err
	}
	ln, err := listen()
	if err != nil {
		return err
	}
	if err := os.WriteFile(addrPath(), []byte(ln.Addr().String()), 0o644); err != nil {
		log.Printf("recording address: %v", err)
	}
	defer os.Remove(addrPath())
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s := &server.Server{
		Herdr: h, Tracker: graph.NewTracker(), Web: web,
		Poll: time.Second, Idle: 10 * time.Minute, Font: findFont(),
	}
	log.Printf("serving http://%s", ln.Addr())
	return s.Run(ctx, ln)
}

// findFont looks for an installed Nerd Font to draw Space icons with.
// HERDR_GRAPH_FONT names one directly.
func findFont() string {
	if f := os.Getenv("HERDR_GRAPH_FONT"); f != "" {
		return f
	}
	home, _ := os.UserHomeDir()
	dirs := []string{
		filepath.Join(home, "Library/Fonts"), "/Library/Fonts",
		filepath.Join(home, ".local/share/fonts"), filepath.Join(home, ".fonts"), "/usr/share/fonts",
	}
	names := []string{"SymbolsNerdFontMono-Regular.ttf", "SymbolsNerdFont-Regular.ttf", "*NerdFontMono-Regular.ttf", "*NerdFont-Regular.ttf"}
	for _, name := range names {
		for _, dir := range dirs {
			for _, pattern := range []string{filepath.Join(dir, name), filepath.Join(dir, "*", name)} {
				if m, _ := filepath.Glob(pattern); len(m) > 0 {
					return m[0]
				}
			}
		}
	}
	return ""
}

// listen takes the usual address, or any free port when something else has it.
// An address set with HERDR_GRAPH_ADDR is used as given.
func listen() (net.Listener, error) {
	ln, err := net.Listen("tcp", addr())
	if err == nil || os.Getenv("HERDR_GRAPH_ADDR") != "" {
		if err != nil {
			return nil, fmt.Errorf("listening on %s: %w", addr(), err)
		}
		return ln, nil
	}
	log.Printf("%s is taken (%v), using a free port", addr(), err)
	return net.Listen("tcp", "127.0.0.1:0")
}

// addrPath is where a running server records its address, so `open` finds it
// even on a fallback port.
func addrPath() string { return filepath.Join(stateDir(), "herdr-graph.addr") }

// running returns the URL of a herdr-graph server that is already up, or "".
func running() string {
	if b, err := os.ReadFile(addrPath()); err == nil {
		if url := "http://" + strings.TrimSpace(string(b)); healthy(url) {
			return url
		}
	}
	if url := "http://" + addr(); healthy(url) {
		return url
	}
	return ""
}

func open() error {
	url := running()
	if url == "" {
		if err := startDetached(); err != nil {
			return err
		}
		deadline := time.Now().Add(3 * time.Second)
		for url = running(); url == ""; url = running() {
			if time.Now().After(deadline) {
				return fmt.Errorf("server didn't start; see %s", logPath())
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	browser := "xdg-open"
	if runtime.GOOS == "darwin" {
		browser = "open"
	}
	return exec.Command(browser, url).Run()
}

func healthy(url string) bool {
	c := http.Client{Timeout: 300 * time.Millisecond}
	resp, err := c.Get(url + "/api/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	return resp.StatusCode == http.StatusOK && string(body) == server.HealthReply // not some other app on the port
}

func stateDir() string {
	if dir := os.Getenv("HERDR_PLUGIN_STATE_DIR"); dir != "" {
		return dir
	}
	return os.TempDir()
}

func logPath() string { return filepath.Join(stateDir(), "herdr-graph.log") }

// startDetached runs `herdr-graph serve` in its own session, so it outlives the
// herdr action that started it. It exits by itself once no page is open.
func startDetached() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(logPath()), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(logPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	cmd := exec.Command(exe, "serve")
	cmd.Stdout, cmd.Stderr = f, f
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
