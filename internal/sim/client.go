package sim

import (
	"errors"
	"fmt"
)

// Client represents one live pipe. An ID alone never grants access.
type Client struct {
	label   string
	manager *Manager
	closed  bool
}

func (m *Manager) NewClient() *Client {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.clients == nil {
		m.clients = make(map[string]*Client)
	}
	m.nextClient++
	c := &Client{manager: m, label: fmt.Sprintf("Agent-%02d", m.nextClient)}
	m.clients[c.label] = c
	return c
}

func (c *Client) Open() (string, error) {
	m := c.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	if c.closed {
		return "", errors.New("client disconnected")
	}
	if len(m.sessions) >= 32 {
		return "", errors.New("close unused tabs before opening more MCP sessions")
	}
	return m.create("mcp", c), nil
}

func (c *Client) find(id string) (*Session, error) {
	s, err := c.manager.find(id)
	if err != nil || s.owner != c || c.closed {
		return nil, errors.New("unknown or closed MCP session")
	}
	if s.paused {
		return nil, errors.New("paused by operator; no input accepted")
	}
	return s, nil
}

func (c *Client) Close(id string) error {
	m := c.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := c.find(id)
	if err != nil {
		return err
	}
	if s.borrowed {
		return errors.New("desktop tab cannot be deleted by MCP; use release_session")
	}
	return m.close(id)
}

// Detach leaves the desktop tabs and their output intact for manual use.
func (c *Client) Detach() {
	m := c.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	c.closed = true
	delete(m.clients, c.label)
	for _, s := range m.sessions {
		if s.owner == c || s.offered == c {
			s.resetControl()
		}
	}
}

// Begin validates the cursor before applying input, exactly once. Hold only
// the per-session interaction lock while waiting for the WebView to catch up.
func (c *Client) Begin(id, input string, since *int) (int, func(), error) {
	m := c.manager
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, err := c.find(id)
	if err != nil {
		return 0, nil, err
	}
	if !s.interact.TryLock() {
		return 0, nil, errors.New("another interaction is pending on this tab")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	cursor := s.rev
	if since != nil {
		cursor = *since
	}
	if cursor < 0 || cursor > s.rev {
		s.interact.Unlock()
		return 0, nil, fmt.Errorf("since must be between 0 and %d", s.rev)
	}
	s.exchange(input, s.rev)
	return cursor, s.interact.Unlock, nil
}

// Read samples the history and screen under one lock. Do not copy history
// on every poll: only materialize it when about to return to the caller.
func (c *Client) Read(id string, since int, full bool) (Observation, Screen, bool, error) {
	m := c.manager
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, err := c.find(id)
	if err != nil {
		return Observation{}, Screen{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := Observation{Revision: s.rev}
	if full {
		v = s.exchange("", since)
	}
	if !s.hasScreen || s.snapshot.Revision != v.Revision {
		return v, Screen{}, false, nil
	}
	return v, s.snapshot, true, nil
}
