package sim

import (
	"fmt"
	"strings"
)

// Screen describes the live terminal grid, not the user's scrollback viewport.
// Cursor coordinates are zero-based cells, not string indices. A cursor at
// Cols is legal in xterm's wrap-pending state. Revision counts output runes.
type Screen struct {
	Revision  int    `json:"revision"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	CursorX   int    `json:"cursor_x"`
	CursorY   int    `json:"cursor_y"`
	Alternate bool   `json:"alternate"`
	Text      string `json:"screen"`
}

func (s *Session) Publish(v Screen) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if v.Revision < 0 || v.Revision > s.rev || (s.hasScreen && v.Revision < s.snapshot.Revision) {
		return 0, fmt.Errorf("invalid or stale screen revision %d", v.Revision)
	}
	if v.Rows <= 0 || v.Cols <= 0 || v.CursorX < 0 || v.CursorX > v.Cols || v.CursorY < 0 || v.CursorY >= v.Rows || strings.Count(v.Text, "\n") != v.Rows-1 {
		return 0, fmt.Errorf("invalid screen geometry")
	}
	// A resize can change the grid without new device output.
	s.snapshot = v
	s.hasScreen = true
	return v.Revision, nil
}

// CurrentScreen never labels a previously painted screen as current when
// asynchronous output has already advanced the session.
func (s *Session) CurrentScreen() (Screen, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot, s.hasScreen && s.snapshot.Revision == s.rev
}
