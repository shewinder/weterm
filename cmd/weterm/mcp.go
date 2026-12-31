package main

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
)

type action struct {
	Expect []string `json:"expect,omitempty" jsonschema:"Wait for any of 1..32 nonempty case-sensitive literal strings (4096 bytes total per batch). Use LF for line breaks. A match continues the batch regardless of which string matched. Timeout stops the batch."`
	Line   *string  `json:"line,omitempty" jsonschema:"Printable text followed by one Enter. An empty string sends Enter alone."`
	Text   *string  `json:"text,omitempty" jsonschema:"Printable text without an implicit Enter."`
	Key    *string  `json:"key,omitempty" jsonschema:"Enter, Space, Tab, Backspace, Escape, Ctrl+C, Up, Down, Right or Left."`
}
type interactArgs struct {
	ID      string   `json:"session_id"`
	Actions []action `json:"actions,omitempty" jsonschema:"Ordered sequence. Each object must have exactly one of line, text, key or expect. Only line appends Enter. Only expect waits between inputs. Omit or use [] to observe only."`
	Since   *int     `json:"since,omitempty" jsonschema:"Previous revision. Omit to start at the current output position."`
	WaitMS  *int     `json:"wait_ms,omitempty" jsonschema:"Shared wait budget in ms, 0..30000 (default 10000 with expect, otherwise 1000)."`
	QuietMS *int     `json:"quiet_ms,omitempty" jsonschema:"Only for a final input or ordinary read. Return after this much silence in ms (default 120). Zero waits the full window."`
}

type closeArgs struct {
	ID string `json:"session_id"`
}
type closed struct {
	ID    string `json:"session_id"`
	State string `json:"state"`
}
type result struct {
	Matched   string `json:"matched,omitempty" jsonschema:"Literal matched by the final expect action."`
	Completed *int   `json:"completed_actions,omitempty" jsonschema:"For batches with expect, number of completed actions. On an unmet expect this is its zero-based index."`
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

// Adjacent sends stay a single write. Each expect ends a step, including
// consecutive waits with no input between them.
type interactionStep struct {
	input  string
	expect []string
	end    int // number of actions completed after this step
}

func (in interactArgs) plan() ([]interactionStep, error) {
	var steps []interactionStep
	var sent, markers int
	var buf strings.Builder
	for i, a := range in.Actions {
		if a.Expect != nil {
			if a.Line != nil || a.Text != nil || a.Key != nil || len(a.Expect) == 0 || len(a.Expect) > 32 {
				return nil, fmt.Errorf("actions[%d]: expect must be the only action and contain 1..32 strings", i)
			}
			for _, marker := range a.Expect {
				markers += len(marker)
				if marker == "" || markers > 4096 {
					return nil, fmt.Errorf("actions[%d]: expect strings must be nonempty and total at most 4096 bytes per batch", i)
				}
			}
			steps = append(steps, interactionStep{input: buf.String(), expect: a.Expect, end: i + 1})
			sent += buf.Len()
			buf.Reset()
			continue
		}
		var text string
		switch {
		case a.Line != nil && a.Text == nil && a.Key == nil:
			text = *a.Line
		case a.Text != nil && a.Line == nil && a.Key == nil:
			text = *a.Text
		case a.Key != nil && a.Line == nil && a.Text == nil:
			key, ok := terminalKeys[*a.Key]
			if !ok {
				return nil, fmt.Errorf("actions[%d]: unsupported key %q", i, *a.Key)
			}
			buf.WriteString(key)
		default:
			return nil, fmt.Errorf("actions[%d]: provide exactly one of line, text, key or expect", i)
		}
		for _, r := range text {
			if !unicode.IsPrint(r) {
				return nil, fmt.Errorf("actions[%d]: use key for control characters", i)
			}
		}
		buf.WriteString(text)
		if a.Line != nil {
			buf.WriteString(terminalKeys["Enter"])
		}
		if sent+buf.Len() > 4096 {
			return nil, errors.New("input exceeds 4096 bytes")
		}
	}
	if len(steps) == 0 || steps[len(steps)-1].end < len(in.Actions) {
		steps = append(steps, interactionStep{input: buf.String(), end: len(in.Actions)})
	}
	return steps, nil
}
