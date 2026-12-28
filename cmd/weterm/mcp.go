package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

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
