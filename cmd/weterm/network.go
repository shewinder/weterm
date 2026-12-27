package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"weterm.local/weterm/internal/live"
	"weterm.local/weterm/internal/sim"
)

// Never register a real transport in sim.Manager. MCP receives only that manager.
type networkTabs struct {
	mu           sync.Mutex
	next         int
	tabs         []connection
	notify       func(string)
	shuttingDown bool
}
type connection struct {
	id string
	t  *live.Terminal
}

func (n *networkTabs) lookup(id string) *live.Terminal {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.tabs {
		if c.id == id {
			return c.t
		}
	}
	return nil
}
func (n *networkTabs) shutdown() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.shuttingDown = true
	for _, c := range n.tabs {
		c.t.Close()
	}
	n.tabs = nil
}
func (b *WeTermBridge) ConnectManual(ctx context.Context, o live.Options) (string, error) {
	n := &b.network
	n.mu.Lock()
	n.next++
	id := fmt.Sprintf("net-%02d", n.next)
	notify := n.notify
	n.mu.Unlock()
	if notify == nil || b.smoke {
		return "", errors.New("network unavailable in test window")
	}
	t, err := live.Connect(ctx, o, func() { notify(id) })
	if err != nil {
		return "", err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.shuttingDown || ctx.Err() != nil {
		t.Close()
		return "", errors.New("window closed")
	}
	n.tabs = append(n.tabs, connection{id, t})
	go t.Run()
	return id, nil
}

func (b *WeTermBridge) ResizeManual(id string, cols, rows int) error {
	if t := b.network.lookup(id); t != nil {
		return t.Resize(cols, rows)
	}
	return errors.New("session closed")
}
func (b *WeTermBridge) desktopTabs() []sim.Tab {
	tabs := b.sessions.Tabs()
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, c := range n.tabs {
		tabs = append(tabs, sim.Tab{ID: c.id})
	}
	return tabs
}
func (b *WeTermBridge) closeDesktop(id string) error {
	if !strings.HasPrefix(id, "net-") {
		return b.sessions.Close(id)
	}
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	for i, c := range n.tabs {
		if c.id == id {
			c.t.Close()
			copy(n.tabs[i:], n.tabs[i+1:])
			n.tabs[len(n.tabs)-1] = connection{}
			n.tabs = n.tabs[:len(n.tabs)-1]
			return nil
		}
	}
	return errors.New("session closed")
}
func (b *WeTermBridge) Exchange(id, input string, since int) (live.Delta, error) {
	if strings.HasPrefix(id, "net-") {
		if t := b.network.lookup(id); t != nil {
			return t.Exchange(input, since)
		}
		return live.Delta{}, errors.New("session closed")
	}
	o, err := b.sessions.Exchange(id, input, since)
	return live.Delta{Output: o.Output, Revision: o.Revision, Truncated: o.Truncated}, err
}
