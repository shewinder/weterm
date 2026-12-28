package main

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"weterm.local/weterm/internal/live"
	"weterm.local/weterm/internal/sessionview"
)

// Real transports stay in the desktop. Grants refer to specific live
// connections; neither a tab ID nor a saved profile authorizes access.
type networkTabs struct {
	mu           sync.Mutex
	next         int
	tabs         []*connection
	agents       map[string]*deviceAgent
	sshProfiles  []AgentSSHProfile
	nextAgent    int
	notify       func(string)
	loopbackOnly bool
	shuttingDown bool
}
type connection struct {
	id, host, protocol string
	port               int
	agentTab           *sessionview.Tab
	t                  *live.Terminal
	screen             sessionview.Screen
	grant              *grant
	writing            bool
}

func (n *networkTabs) find(id string) *connection {
	for _, c := range n.tabs {
		if c.id == id {
			return c
		}
	}
	return nil
}

func (n *networkTabs) lookup(id string) *live.Terminal {
	n.mu.Lock()
	defer n.mu.Unlock()
	if c := n.find(id); c != nil {
		return c.t
	}
	return nil
}
func (n *networkTabs) shutdown() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.shuttingDown = true
	for _, c := range n.tabs {
		c.revoke()
		c.t.Close()
	}
	n.tabs = nil
}
func (b *WeTermBridge) ConnectManual(ctx context.Context, o live.Options) (string, error) {
	if b.testWindow {
		return "", errors.New("network unavailable in test window")
	}
	return b.network.connect(ctx, o, nil, b.mcpTabsChanged)
}

func (n *networkTabs) connect(ctx context.Context, o live.Options, owner *deviceAgent, changed func()) (string, error) {
	n.mu.Lock()
	if n.shuttingDown || n.notify == nil || (owner != nil && n.agents[owner.name] != owner) || (n.loopbackOnly && o.Host != "127.0.0.1") {
		n.mu.Unlock()
		return "", errors.New("desktop unavailable")
	}
	n.next++
	id := fmt.Sprintf("net-%02d", n.next)
	notify := n.notify
	n.mu.Unlock()
	return n.connectTab(ctx, o, id, notify, owner, changed)
}

func (n *networkTabs) connectTab(ctx context.Context, o live.Options, id string, notify func(string), owner *deviceAgent, changed func()) (string, error) {
	t, err := live.Connect(ctx, o, func() { notify(id) })
	if err != nil {
		return "", err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.shuttingDown || ctx.Err() != nil || (owner != nil && n.agents[owner.name] != owner) {
		t.Close()
		return "", errors.New("desktop or client disconnected")
	}
	c := &connection{id: id, t: t, host: o.Host, protocol: o.Protocol, port: o.Port}
	if owner != nil {
		c.agentTab = &sessionview.Tab{ID: id, Host: o.Host, Protocol: o.Protocol, Port: o.Port,
			Encoding: o.Encoding, Enter: o.Enter, Backspace: o.Backspace, TerminalType: o.TerminalType}
		c.grant = &grant{agent: owner, created: true, claimed: true, cancelled: make(chan struct{})}
	}
	n.tabs = append(n.tabs, c)
	go func() {
		t.Run()
		n.mu.Lock()
		c.revoke()
		n.mu.Unlock()
		if changed != nil {
			changed()
		}
	}()
	return id, nil
}

func (b *WeTermBridge) ResizeManual(id string, cols, rows int) error {
	if t := b.network.lookup(id); t != nil {
		return t.Resize(cols, rows)
	}
	return errors.New("session closed")
}
func (b *WeTermBridge) desktopTabs() []sessionview.Tab {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	tabs := make([]sessionview.Tab, 0, len(n.tabs))
	for _, c := range n.tabs {
		tabs = append(tabs, c.tab())
	}
	return tabs
}
func (b *WeTermBridge) closeDesktop(id string) error {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.closeLocked(id)
}

func (n *networkTabs) closeLocked(id string) error {
	for i, c := range n.tabs {
		if c.id == id {
			c.revoke()
			c.t.Close()
			copy(n.tabs[i:], n.tabs[i+1:])
			n.tabs[len(n.tabs)-1] = nil
			n.tabs = n.tabs[:len(n.tabs)-1]
			return nil
		}
	}
	return errors.New("session closed")
}
func (b *WeTermBridge) Exchange(id, input string, since int) (live.Delta, error) {
	n := &b.network
	n.mu.Lock()
	c := n.find(id)
	if c == nil {
		n.mu.Unlock()
		return live.Delta{}, errors.New("session closed")
	}
	if input != "" {
		if c.grant != nil || c.writing {
			n.mu.Unlock()
			return live.Delta{}, errors.New("session controlled by MCP")
		}
		c.writing = true
		defer func() { n.mu.Lock(); c.writing = false; n.mu.Unlock() }()
	}
	n.mu.Unlock()
	return c.t.Exchange(input, since)
}
