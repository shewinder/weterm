package sim

import (
	"errors"
	"slices"
)

// A grant is for a specific live pipe, not a reusable terminal ID.
func describe(s *Session) Tab {
	t := Tab{ID: s.id, Managed: s.owner != nil, Paused: s.paused, Borrowed: s.borrowed, Offered: s.offered != nil}
	if s.owner != nil {
		t.Peer = s.owner.label
	} else if s.offered != nil {
		t.Peer = s.offered.label
	}
	return t
}
func (s *Session) resetControl() {
	s.offered = nil
	s.owner = nil
	s.paused = false
	s.borrowed = false
}
func (m *Manager) Peers() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	labels := make([]string, 0, len(m.clients))
	for name := range m.clients {
		labels = append(labels, name)
	}
	slices.Sort(labels)
	return labels
}

// Only the desktop can initiate or resume a loan. Neither pause nor recall
// blocks on an outstanding observation or attempts to undo earlier input.
func (m *Manager) Control(id, op, peer string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil {
		return err
	}
	if op == "offer" {
		if s.owner != nil || s.offered != nil {
			return errors.New("请先收回当前委托")
		}
		c := m.clients[peer]
		if c == nil {
			return errors.New("所选客户端已断开")
		}
		s.offered = c
		return nil
	}
	if peer == "" || describe(s).Peer != peer {
		return errors.New("会话控制状态已变化")
	}
	switch op {
	case "recall":
		s.resetControl()
	case "pause":
		if s.owner == nil || s.paused {
			return errors.New("当前不可暂停")
		}
		s.paused = true
	case "resume":
		if !s.paused {
			return errors.New("当前未暂停")
		}
		// Do not allow a pre-pause wait to become valid after resuming.
		if !s.interact.TryLock() {
			return errors.New("正在结束上次交互，请稍后再试")
		}
		s.interact.Unlock()
		s.paused = false
	default:
		return errors.New("unknown control operation")
	}
	return nil
}
func (c *Client) Visible() (string, []Tab) {
	m := c.manager
	m.mu.RLock()
	defer m.mu.RUnlock()
	tabs := make([]Tab, 0)
	for _, s := range m.sessions {
		if s.owner == c || s.offered == c {
			tabs = append(tabs, describe(s))
		}
	}
	return c.label, tabs
}
func (c *Client) Claim(id string) error {
	m := c.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil || c.closed || s.offered != c || s.owner != nil {
		return errors.New("no active offer for this client")
	}
	if !s.interact.TryLock() {
		return errors.New("previous observation ending; retry claim")
	}
	s.interact.Unlock()
	s.offered = nil
	s.owner = c
	s.borrowed = true
	return nil
}
func (c *Client) Release(id string) error {
	m := c.manager
	m.mu.Lock()
	defer m.mu.Unlock()
	s, err := m.find(id)
	if err != nil || c.closed || s.owner != c {
		return errors.New("not your session")
	}
	s.resetControl()
	return nil
}
