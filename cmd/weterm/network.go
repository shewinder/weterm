package main

import (
	"context"
	"encoding/json"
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
	logDir       string // Snapshot the recording preference when opening each tab.
}
type connection struct {
	id, host, protocol, username string
	quick                        *quickRun
	cancelRedial                 context.CancelFunc
	log                          *sessionLogger
	port                         int
	duplicateOptions             []byte
	agentTab                     *sessionview.Tab
	t                            *live.Terminal
	screen                       sessionview.Screen
	grant                        *grant
	writing                      bool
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

// Called under networkTabs.mu. Closing a tab also interrupts any ongoing dial.
func (c *connection) close() {
	if c.cancelRedial != nil {
		c.cancelRedial()
	}
	c.revoke()
	c.t.Close()
	c.log.close()
}

func (n *networkTabs) shutdown() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.shuttingDown = true
	for _, c := range n.tabs {
		c.close()
	}
	n.tabs = nil
}
func (b *WeTermBridge) ConnectManual(ctx context.Context, o live.Options) (string, error) {
	if b.testWindow {
		return "", errors.New("network unavailable in test window")
	}
	return b.network.connect(ctx, o, nil, b.mcpTabsChanged)
}

// Keep the dial parameters only for the lifetime of the tab. NoDefaultKeys
// is internal to Go and deliberately excluded from the desktop Options JSON.
type tabDial struct {
	Options       live.Options
	NoDefaultKeys bool
}

func protectTabDial(o live.Options) []byte {
	// Approval of a changed SSH key is valid only for the original handshake.
	o.TrustHostKey = false
	raw, err := json.Marshal(tabDial{Options: o, NoDefaultKeys: o.NoDefaultKeys})
	if err != nil {
		return nil
	}
	defer clear(raw)
	// Failure to cache credentials must not prevent the original connection.
	encrypted, _ := protectCredential(raw, true)
	return encrypted
}

// DuplicateTab always dials a separate manual connection, even when the
// source is currently controlled by an Agent.
func (b *WeTermBridge) DuplicateTab(ctx context.Context, id string) (string, error) {
	n := &b.network
	n.mu.Lock()
	c := n.find(id)
	if c == nil {
		n.mu.Unlock()
		return "", errors.New("标签已关闭")
	}
	encrypted := c.duplicateOptions
	n.mu.Unlock()
	opts, err := restoreTabDial(encrypted)
	if err != nil {
		return "", err
	}
	return n.connect(ctx, opts, nil, b.mcpTabsChanged)
}

func restoreTabDial(encrypted []byte) (live.Options, error) {
	if len(encrypted) == 0 {
		return live.Options{}, errors.New("无法复用此标签的连接参数")
	}
	raw, err := protectCredential(encrypted, false)
	if err != nil {
		return live.Options{}, errors.New("无法读取临时连接参数")
	}
	defer clear(raw)
	var dial tabDial
	if err := json.Unmarshal(raw, &dial); err != nil {
		return live.Options{}, errors.New("临时连接参数无效")
	}
	dial.Options.NoDefaultKeys = dial.NoDefaultKeys
	return dial.Options, nil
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
	c := &connection{id: id, t: t, host: o.Host, username: o.Username, protocol: o.Protocol, port: o.Port, duplicateOptions: protectTabDial(o)}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.shuttingDown || ctx.Err() != nil || (owner != nil && n.agents[owner.name] != owner) {
		t.Close()
		return "", errors.New("desktop or client disconnected")
	}
	if n.logDir != "" {
		c.log = openSessionLog(n.logDir, id, o)
	}
	if owner != nil {
		c.agentTab = &sessionview.Tab{ID: id, Host: o.Host, Protocol: o.Protocol, Port: o.Port,
			Encoding: o.Encoding, Enter: o.Enter, Backspace: o.Backspace, TerminalType: o.TerminalType}
		c.grant = &grant{agent: owner, created: true, claimed: true, cancelled: make(chan struct{})}
	}
	n.tabs = append(n.tabs, c)
	go n.run(c, changed)
	return id, nil
}

func (n *networkTabs) run(c *connection, changed func()) {
	c.t.Run()
	n.mu.Lock()
	c.revoke()
	n.mu.Unlock()
	if changed != nil {
		changed()
	}
}

// ReconnectManual replaces only a disconnected tab. A fresh connection object
// keeps old readers, grants and screen revisions separate from the new stream.
func (b *WeTermBridge) ReconnectManual(ctx context.Context, id string) error {
	n := &b.network
	n.mu.Lock()
	old := n.find(id)
	if old == nil || n.shuttingDown || n.notify == nil {
		n.mu.Unlock()
		return errors.New("标签已关闭")
	}
	if _, closed := old.t.Position(); !closed {
		n.mu.Unlock()
		return errors.New("会话尚未断开")
	}
	if old.cancelRedial != nil || old.grant != nil || old.quick != nil || old.writing {
		n.mu.Unlock()
		return errors.New("会话正在使用中，请稍后重试")
	}
	ctx, cancel := context.WithCancel(ctx)
	old.cancelRedial = cancel
	notify := n.notify
	n.mu.Unlock()
	defer func() {
		cancel()
		n.mu.Lock()
		old.cancelRedial = nil
		n.mu.Unlock()
	}()
	opts, err := restoreTabDial(old.duplicateOptions)
	if err != nil {
		return err
	}
	t, err := live.Connect(ctx, opts, func() { notify(id) })
	if err != nil {
		return err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.shuttingDown && ctx.Err() == nil {
		for i, tab := range n.tabs {
			if tab != old {
				continue
			}
			next := &connection{id: id, t: t, host: old.host, protocol: old.protocol, port: old.port, username: old.username,
				agentTab: old.agentTab, duplicateOptions: old.duplicateOptions}
			next.log = old.log
			n.tabs[i] = next
			go n.run(next, b.mcpTabsChanged)
			return nil
		}
	}
	t.Close()
	if err := ctx.Err(); err != nil {
		return err
	}
	return errors.New("标签已关闭")
}

// Look up the current transport, since reconnecting can change the peer IP.
func (b *WeTermBridge) RemoteIP(id string) (string, error) {
	if t := b.network.lookup(id); t != nil {
		if ip := t.RemoteIP(); ip != "" {
			return ip, nil
		}
	}
	return "", errors.New("无法获取设备 IP")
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
		tab := c.tab()
		tab.Logging = c.log != nil
		tabs = append(tabs, tab)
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
			c.close()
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
		if c.quick != nil {
			n.mu.Unlock()
			return live.Delta{}, errors.New("quick command running")
		}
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
