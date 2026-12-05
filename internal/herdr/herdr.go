// Package herdr talks to herdr through its CLI, which is the whole plugin API.
package herdr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Agent is one entry from `herdr agent list`. Only the fields the graph uses are decoded.
type Agent struct {
	Agent       string `json:"agent"`
	Status      string `json:"agent_status"`
	Cwd         string `json:"cwd"`
	Focused     bool   `json:"focused"`
	PaneID      string `json:"pane_id"`
	TabID       string `json:"tab_id"`
	WorkspaceID string `json:"workspace_id"`
	Title       string `json:"terminal_title_stripped"`
	Seq         uint64 `json:"state_change_seq"`
}

// Workspace is one entry from `herdr workspace list`: a Space and the name you gave it.
type Workspace struct {
	ID     string `json:"workspace_id"`
	Label  string `json:"label"`
	Tokens struct {
		Label string `json:"label"`
	} `json:"tokens"`
}

// Icon returns the glyph a plugin such as herdr-spaces put in front of the Space's
// name, reported as a "<icon> <name>" label token, or "" when there isn't one.
func (w Workspace) Icon() string {
	full := w.Tokens.Label
	if w.Label == "" || !strings.HasSuffix(full, " "+w.Label) {
		return ""
	}
	icon := strings.TrimSpace(strings.TrimSuffix(full, " "+w.Label))
	if n := len([]rune(icon)); n == 0 || n > 2 {
		return ""
	}
	return icon
}

// Runner runs a command and returns its stdout. Tests swap it for a fake.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Client calls the herdr binary.
type Client struct {
	Bin string
	Run Runner
}

// New returns a client for the herdr binary herdr gave the plugin, or the one on PATH.
func New() *Client {
	bin := os.Getenv("HERDR_BIN_PATH")
	if bin == "" {
		bin = "herdr"
	}
	return &Client{Bin: bin, Run: run}
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// ListAgents returns every agent herdr knows about.
func (c *Client) ListAgents(ctx context.Context) ([]Agent, error) {
	out, err := c.Run(ctx, c.Bin, "agent", "list")
	if err != nil {
		return nil, err
	}
	return ParseAgentList(out)
}

// ListWorkspaces returns every Space with its name.
func (c *Client) ListWorkspaces(ctx context.Context) ([]Workspace, error) {
	out, err := c.Run(ctx, c.Bin, "workspace", "list")
	if err != nil {
		return nil, err
	}
	var env struct {
		Result *struct {
			Workspaces []Workspace `json:"workspaces"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(out, &env); err != nil {
		return nil, fmt.Errorf("decoding workspace list: %w", err)
	}
	if env.Error != nil {
		return nil, fmt.Errorf("herdr: %s", env.Error.Message)
	}
	if env.Result == nil {
		return nil, errors.New("herdr: workspace list had no result")
	}
	return env.Result.Workspaces, nil
}

// Focus switches herdr to the agent in the given pane.
func (c *Client) Focus(ctx context.Context, pane string) error {
	_, err := c.Run(ctx, c.Bin, "agent", "focus", pane)
	return err
}

// ParseAgentList decodes the JSON envelope `herdr agent list` prints.
func ParseAgentList(b []byte) ([]Agent, error) {
	var env struct {
		Result *struct {
			Agents []Agent `json:"agents"`
		} `json:"result"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &env); err != nil {
		return nil, fmt.Errorf("decoding agent list: %w", err)
	}
	if env.Error != nil {
		return nil, fmt.Errorf("herdr: %s", env.Error.Message)
	}
	if env.Result == nil {
		return nil, errors.New("herdr: agent list had no result")
	}
	return env.Result.Agents, nil
}
