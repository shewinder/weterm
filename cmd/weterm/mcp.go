package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"strings"
	"time"
	"unicode"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"weterm.local/weterm/internal/sim"
)

type labServer struct {
	client      *sim.Client
	tabsChanged func()
	output      func(string)
}

type openArgs struct {
	WaitMS *int `json:"wait_ms,omitempty" jsonschema:"Maximum first-screen wait in ms (default 1000)."`
}
type action struct {
	Line *string `json:"line,omitempty" jsonschema:"Printable text followed by one Enter. An empty string sends Enter alone."`
	Text *string `json:"text,omitempty" jsonschema:"Printable text without an implicit Enter."`
	Key  *string `json:"key,omitempty" jsonschema:"Enter, Space, Tab, Backspace, Escape, Ctrl+C, Up, Down, Right or Left."`
}
type interactArgs struct {
	ID      string   `json:"session_id"`
	Actions []action `json:"actions,omitempty" jsonschema:"Ordered sequence. Each object must have exactly one of line, text or key. Only line appends Enter. No wait between actions. Omit or use [] to observe only."`
	Since   *int     `json:"since,omitempty" jsonschema:"Previous revision. Omit to start at the current output position."`
	WaitMS  *int     `json:"wait_ms,omitempty" jsonschema:"Observation deadline in ms (default 1000)."`
	QuietMS *int     `json:"quiet_ms,omitempty" jsonschema:"Return after this much silence in ms (default 120). Zero waits the full window."`
}

type closeArgs struct {
	ID string `json:"session_id"`
}
type closed struct {
	ID    string `json:"session_id"`
	State string `json:"state"`
}
type result struct {
	ID        string `json:"session_id"`
	State     string `json:"state"`
	Revision  int    `json:"revision"`
	Output    string `json:"new_output"`
	Truncated bool   `json:"truncated"`
	Screen    string `json:"screen"`
	Pending   bool   `json:"screen_pending"`
	Stop      string `json:"stop_reason"`
}

func duration(n *int, fallback int) (time.Duration, error) {
	if n != nil {
		fallback = *n
	}
	if fallback < 0 || fallback > 30000 {
		return 0, errors.New("wait_ms and quiet_ms must be 0..30000")
	}
	return time.Duration(fallback) * time.Millisecond, nil
}

var terminalKeys = map[string]string{
	"Enter": "\r", "Space": " ", "Tab": "\t", "Backspace": "\x7f", "Escape": "\x1b", "Ctrl+C": "\x03",
	"Up": "\x1b[A", "Down": "\x1b[B", "Right": "\x1b[C", "Left": "\x1b[D",
}

// Encode the whole batch before claiming a tab or writing any bytes.
func (in interactArgs) payload() (string, error) {
	var buf strings.Builder
	for i, a := range in.Actions {
		var text string
		switch {
		case a.Line != nil && a.Text == nil && a.Key == nil:
			text = *a.Line
		case a.Text != nil && a.Line == nil && a.Key == nil:
			text = *a.Text
		case a.Key != nil && a.Line == nil && a.Text == nil:
			key, ok := terminalKeys[*a.Key]
			if !ok {
				return "", fmt.Errorf("actions[%d]: unsupported key %q", i, *a.Key)
			}
			buf.WriteString(key)
		default:
			return "", fmt.Errorf("actions[%d]: provide exactly one of line, text or key", i)
		}
		for _, r := range text {
			if !unicode.IsPrint(r) {
				return "", fmt.Errorf("actions[%d]: use key for control characters", i)
			}
		}
		buf.WriteString(text)
		if a.Line != nil {
			buf.WriteString(terminalKeys["Enter"])
		}
		if buf.Len() > 4096 {
			return "", errors.New("input exceeds 4096 bytes")
		}
	}
	return buf.String(), nil
}

func (s *labServer) open(ctx context.Context, _ *mcp.CallToolRequest, in openArgs) (*mcp.CallToolResult, result, error) {
	wait, err := duration(in.WaitMS, 1000)
	if err != nil {
		return nil, result{}, err
	}
	id, err := s.client.Open()
	if err != nil {
		return nil, result{}, err
	}
	s.tabsChanged()
	zero := 0
	out, err := s.observe(ctx, id, "", &zero, wait, time.Millisecond)
	if err != nil {
		_ = s.client.Close(id)
		s.tabsChanged()
	}
	return nil, out, err
}

func (s *labServer) interact(ctx context.Context, _ *mcp.CallToolRequest, in interactArgs) (*mcp.CallToolResult, result, error) {
	wait, err := duration(in.WaitMS, 1000)
	if err != nil {
		return nil, result{}, err
	}
	quiet, err := duration(in.QuietMS, 120)
	if err != nil {
		return nil, result{}, err
	}
	input, err := in.payload()
	if err != nil {
		return nil, result{}, err
	}
	out, err := s.observe(ctx, in.ID, input, in.Since, wait, quiet)
	return nil, out, err
}

// Write once. Poll only the in-memory revision and acknowledged grid; no
// WebView request per poll, and no lock held across a render or timer wait.
func (s *labServer) observe(ctx context.Context, id, input string, since *int, wait, quiet time.Duration) (result, error) {
	if err := ctx.Err(); err != nil {
		return result{}, err
	}
	cursor, release, err := s.client.Begin(id, input, since)
	if err != nil {
		return result{}, err
	}
	defer release()
	if input != "" {
		s.output(id)
	}
	deadline := time.Now().Add(wait)
	last, changed := cursor, time.Now()
	for {
		o, _, ready, err := s.client.Read(id, cursor, false)
		if err != nil {
			return result{}, err
		}
		if o.Revision != last {
			last, changed = o.Revision, time.Now()
		}
		expired := time.Until(deadline) <= 0
		if expired || (ready && quiet > 0 && last > cursor && time.Since(changed) >= quiet) {
			delta, grid, current, err := s.client.Read(id, cursor, true)
			if err != nil {
				return result{}, err
			}
			if !expired && (!current || delta.Revision != last) {
				continue
			}
			reason := "quiet"
			if expired {
				reason = "timeout"
			}
			return result{ID: id, State: "open", Revision: delta.Revision, Output: delta.Output,
				Truncated: delta.Truncated, Screen: grid.Text, Pending: !current, Stop: reason}, nil
		}
		select {
		case <-ctx.Done():
			return result{}, ctx.Err()
		case <-time.After(min(15*time.Millisecond, time.Until(deadline))):
		}
	}
}

func (s *labServer) close(_ context.Context, _ *mcp.CallToolRequest, in closeArgs) (*mcp.CallToolResult, closed, error) {
	if err := s.client.Close(in.ID); err != nil {
		return nil, closed{}, err
	}
	s.tabsChanged()
	return nil, closed{ID: in.ID, State: "closed"}, nil
}

type sessionList struct {
	Client   string    `json:"client"`
	Sessions []sim.Tab `json:"sessions"`
}

func (s *labServer) list(_ context.Context, _ *mcp.CallToolRequest, _ struct{}) (*mcp.CallToolResult, sessionList, error) {
	name, tabs := s.client.Visible()
	return nil, sessionList{name, tabs}, nil
}
func (s *labServer) claim(_ context.Context, _ *mcp.CallToolRequest, in closeArgs) (*mcp.CallToolResult, closed, error) {
	if err := s.client.Claim(in.ID); err != nil {
		return nil, closed{}, err
	}
	s.tabsChanged()
	return nil, closed{ID: in.ID, State: "claimed"}, nil
}
func (s *labServer) release(_ context.Context, _ *mcp.CallToolRequest, in closeArgs) (*mcp.CallToolResult, closed, error) {
	if err := s.client.Release(in.ID); err != nil {
		return nil, closed{}, err
	}
	s.tabsChanged()
	return nil, closed{ID: in.ID, State: "released"}, nil
}
func (s *labServer) server() *mcp.Server {
	return labTools(nil, func(*mcp.ServerSession) *labServer { return s })
}

func labTools(opts *mcp.ServerOptions, resolve func(*mcp.ServerSession) *labServer) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "weterm", Version: "0.6.0"}, opts)
	mcp.AddTool(server, &mcp.Tool{Name: "open", Description: "Create a new in-memory WeTerm simulator tab. No network or shell. No host or credentials."}, withPeer(resolve, (*labServer).open))
	mcp.AddTool(server, &mcp.Tool{Name: "interact", Description: "Only use simulated tabs you opened or explicitly claimed. Commands: help, echo, status, progress, clear. Mix line (text plus Enter), text and key objects in actions. Continue observing with actions=[] and since=revision. Quiet or timeout does not mean completion. If screen_pending, screen is empty; do not resend input."}, withPeer(resolve, (*labServer).interact))
	mcp.AddTool(server, &mcp.Tool{Name: "close", Description: "Close and discard one simulator tab opened by this client."}, withPeer(resolve, (*labServer).close))
	mcp.AddTool(server, &mcp.Tool{Name: "list_sessions", Description: "Show this client's Agent label and only its own and explicitly offered simulator tabs. Tell the user the label before requesting a loan."}, withPeer(resolve, (*labServer).list))
	mcp.AddTool(server, &mcp.Tool{Name: "claim_session", Description: "Accept a simulator tab offered to this specific connection. Use interact with actions=[] and since=0 to observe the retained context."}, withPeer(resolve, (*labServer).claim))
	mcp.AddTool(server, &mcp.Tool{Name: "release_session", Description: "Return a controlled simulator tab to the desktop, preserving its contents. A new grant is required to reclaim."}, withPeer(resolve, (*labServer).release))
	return server
}

func serveLab(ctx context.Context, l net.Listener, m *sim.Manager, tabsChanged func(), output func(string)) {
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("MCP listener: %v", err)
			}
			return
		}
		go func() {
			defer conn.Close()
			s := &labServer{m.NewClient(), tabsChanged, output}
			defer func() {
				s.client.Detach()
				if ctx.Err() == nil {
					tabsChanged()
				}
			}()
			tabsChanged() // the desktop can now select this connection
			err := s.server().Run(ctx, &mcp.IOTransport{Reader: conn, Writer: conn, MaxLineLength: 128 << 10})
			if err != nil && ctx.Err() == nil {
				log.Printf("MCP: %v", err)
			}
		}()
	}
}
