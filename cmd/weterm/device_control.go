package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"weterm.local/weterm/internal/sessionview"
)

// All mutable fields below are guarded by networkTabs.mu. A fresh grant is
// allocated on each handoff. Old requests cannot follow a later handoff.
type deviceAgent struct {
	n        *networkTabs
	name     string
	internal bool
	changed  func()
}

type grant struct {
	// Open offers have no assigned agent until claimed. Only these offers
	// return to the waiting state when the owner releases or disconnects.
	openOffer             bool
	created               bool // Only the original open grant can close the transport.
	agent                 *deviceAgent
	floor                 int
	claimed, paused, busy bool
	cancelled             chan struct{}
}

func (n *networkTabs) attach(changed func()) *deviceAgent {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.agents == nil {
		n.agents = make(map[string]*deviceAgent)
	}
	n.nextAgent++
	a := &deviceAgent{n: n, name: fmt.Sprintf("HTTP-%02d", n.nextAgent), changed: changed}
	n.agents[a.name] = a
	return a
}
func (n *networkTabs) attachAPI(changed func()) *deviceAgent {
	n.mu.Lock()
	if n.agents == nil {
		n.agents = make(map[string]*deviceAgent)
	}
	n.nextAgent++
	a := &deviceAgent{n: n, name: "API", internal: true, changed: changed}
	n.agents[a.name] = a
	n.mu.Unlock()
	if changed != nil {
		changed()
	}
	return a
}
func (a *deviceAgent) detach() {
	n := a.n
	n.mu.Lock()
	defer n.mu.Unlock()
	delete(n.agents, a.name)
	for _, c := range n.tabs {
		if c.grant != nil && c.grant.agent == a {
			c.releaseAgent()
		}
	}
}
func (n *networkTabs) peers() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	names := make([]string, 0, len(n.agents))
	for name := range n.agents {
		if a := n.agents[name]; !a.internal {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}
func (c *connection) tab() sessionview.Tab {
	t := sessionview.Tab{ID: c.id}
	if c.agentTab != nil {
		t = *c.agentTab
	}
	if g := c.grant; g != nil {
		if g.agent != nil {
			t.Peer = g.agent.name
		}
		t.Offered = !g.claimed
		t.Managed = g.claimed
		t.Borrowed = g.claimed
		t.Paused = g.paused
	}
	return t
}
func (c *connection) revoke() {
	if c.quick != nil {
		c.quick.cancel()
	}
	if g := c.grant; g != nil {
		if !g.paused {
			close(g.cancelled)
		}
		c.grant = nil
	}
}

// Caller holds networkTabs.mu. Never reuse the previous owner's grant:
// its outstanding interactions must stay cancelled.
func (c *connection) releaseAgent() {
	g := c.grant
	c.revoke()
	if g == nil || !g.openOffer {
		return
	}
	rev, offline := c.t.Position()
	if offline {
		return
	}
	c.grant = &grant{openOffer: true, paused: g.paused, floor: rev, cancelled: make(chan struct{})}
}

func (g *grant) visibleTo(a *deviceAgent) bool {
	return g != nil && (g.agent == a || (g.openOffer && g.agent == nil && !g.paused))
}

func (n *networkTabs) control(id, op, peer string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.find(id)
	if c == nil {
		return errors.New("会话已关闭")
	}
	g := c.grant
	if op == "offer" {
		a := n.agents[peer]
		if peer != "" && a == nil {
			return errors.New("客户端已断开")
		}
		if g != nil || c.writing {
			return errors.New("会话正在使用中")
		}
		rev, offline := c.t.Position()
		if offline {
			return errors.New("会话已断开")
		}
		c.t.CancelLogin()
		c.grant = &grant{agent: a, openOffer: peer == "", floor: rev, cancelled: make(chan struct{})}
		return nil
	}
	if g == nil || c.tab().Peer != peer {
		return errors.New("委托状态已变化")
	}
	switch op {
	case "recall":
		c.revoke()
	case "pause":
		if !g.claimed || g.paused {
			return errors.New("无法暂停")
		}
		g.paused = true
		close(g.cancelled)
	case "resume":
		if !g.paused || g.busy || c.writing {
			return errors.New("请稍后恢复")
		}
		g.cancelled = make(chan struct{})
		g.paused = false
	default:
		return errors.New("未知操作")
	}
	return nil
}
func (n *networkTabs) publish(id string, v sessionview.Screen) (int, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	c := n.find(id)
	if c == nil {
		return 0, errors.New("session closed")
	}
	rev, _ := c.t.Position()
	if v.Revision < c.screen.Revision || v.Revision > rev || v.Rows < 1 || v.Cols < 1 || strings.Count(v.Text, "\n") != v.Rows-1 {
		return 0, errors.New("invalid terminal snapshot")
	}
	c.screen = v
	return v.Revision, nil
}

// The caller reserves c.writing under n.mu before unlocking. Network I/O
// must not block the desktop from pausing or recalling a grant.
func (n *networkTabs) sendReserved(c *connection, input string, cursor int) error {
	d, err := c.t.Exchange(input, cursor)
	if err == nil && d.Offline {
		err = errors.New("terminal disconnected")
	}
	n.mu.Lock()
	c.writing = false
	n.mu.Unlock()
	return err
}
