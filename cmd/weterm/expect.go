package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"weterm.local/weterm/internal/live"
)

var errExpectTruncated = errors.New("expect output truncated")

// Match the first occurrence in stream order; array order breaks ties.
func firstMatch(text string, markers []string) (string, string) {
	best, match := len(text), ""
	for _, m := range markers {
		if i := strings.Index(text, m); i >= 0 && i < best {
			best, match = i, m
		}
	}
	if match == "" {
		return "", ""
	}
	return match, text[best+len(match):]
}

// Adjacent expects can consume different parts of the same read. Never
// carry these leftovers across an intervening write or another grant.
type expectCursor struct {
	revision int
	pending  string
}

// Read outside the tab lock, only on a revision change. Normalize the raw
// wait window together so markers and ANSI sequences may span packets.
func (c *expectCursor) wait(ctx context.Context, t *live.Terminal, cancelled <-chan struct{}, deadline time.Time, markers []string) (string, error) {
	from := c.revision
	if m, rest := firstMatch(c.pending, markers); m != "" {
		c.pending = rest
		return m, nil
	}
	for {
		pos, offline := t.Position()
		if offline {
			return "", noGrant
		}
		if pos != c.revision {
			d, err := t.Exchange("", from)
			if err != nil || d.Offline {
				return "", noGrant
			}
			if d.Truncated {
				return "", errExpectTruncated
			}
			c.revision = d.Revision
			if m, rest := firstMatch(c.pending+cleanOutput(d.Output), markers); m != "" {
				c.pending = rest
				return m, nil
			}
		}
		left := time.Until(deadline)
		if left <= 0 {
			return "", nil
		}
		select {
		case <-cancelled:
			return "", noGrant
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(min(15*time.Millisecond, left)):
		}
	}
}
