package sim

import (
	"fmt"
	"slices"
	"sync"
)

// Manager owns the live fixtures in tab creation order. Selection is a UI
// concern: no backend operation implicitly targets the foreground tab.
type Manager struct {
	nextClient uint64
	clients    map[string]*Client
	mu         sync.RWMutex
	next       uint64
	sessions   []*Session
}

func (m *Manager) Create() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.create("lab", nil)
}

func (m *Manager) create(prefix string, owner *Client) string {
	m.next++ // Never recycle an ID: delayed events cannot target a replacement.
	id := fmt.Sprintf("%s-%02d", prefix, m.next)
	m.sessions = append(m.sessions, &Session{id: id, owner: owner})
	return id
}

type Tab struct {
	Host     string `json:"host"`
	Protocol string `json:"protocol"`
	Port     int    `json:"port"`
	Peer     string `json:"peer"`
	Offered  bool   `json:"offered"`
	Paused   bool   `json:"paused"`
	Borrowed bool   `json:"borrowed"`
	ID       string `json:"id"`
	Managed  bool   `json:"managed"`
}

func (m *Manager) Tabs() []Tab {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tabs := make([]Tab, len(m.sessions))
	for i, s := range m.sessions {
		tabs[i] = describe(s)
	}
	return tabs
}

func (m *Manager) List() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	ids := make([]string, len(m.sessions))
	for i, s := range m.sessions {
		ids[i] = s.id
	}
	return ids
}

func (m *Manager) Close(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.close(id)
}

func (m *Manager) close(id string) error {
	for i, s := range m.sessions {
		if s.id == id {
			m.sessions = slices.Delete(m.sessions, i, i+1)
			return nil
		}
	}
	return fmt.Errorf("unknown or closed session: %s", id)
}

// Call with mu held. The read lock spans each in-memory operation so Close
// cannot return before an in-flight update to this session has finished.
func (m *Manager) find(id string) (*Session, error) {
	for _, s := range m.sessions {
		if s.id == id {
			return s, nil
		}
	}
	return nil, fmt.Errorf("unknown or closed session: %s", id)
}

func (m *Manager) Exchange(id, input string, since int) (Observation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, err := m.find(id)
	if err != nil {
		return Observation{}, err
	}
	if input != "" && (s.owner != nil || s.offered != nil) {
		return Observation{}, fmt.Errorf("session controlled by MCP")
	}
	return s.Exchange(input, since), nil
}

func (m *Manager) Publish(id string, v Screen) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, err := m.find(id)
	if err != nil {
		return 0, err
	}
	return s.Publish(v)
}

func (m *Manager) CurrentScreen(id string) (Screen, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, err := m.find(id)
	if err != nil {
		return Screen{}, false
	}
	return s.CurrentScreen()
}

// Return only changed IDs. Emit events after unlocking the registry.
func (m *Manager) Tick() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var changed []string
	for _, s := range m.sessions {
		if s.Tick() {
			changed = append(changed, s.id)
		}
	}
	return changed
}
