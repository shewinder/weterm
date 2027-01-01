package main

import (
	"strings"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/egoist/mygo"
)

const maxQuickLogBytes = 16 << 10

type QuickLogLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
	Time  string `json:"time"`
}

type QuickOutput struct {
	ID    string         `json:"id"`
	Token string         `json:"token"`
	Name  string         `json:"name"`
	Lines []QuickLogLine `json:"lines"`
}

var quickOutput = mygo.NewEvent[QuickOutput]("quick-output")

// A timer flushes bursts even while the script is waiting for the device.
// RunQuick drains the final batch before returning, including on cancellation.
type quickLogBuffer struct {
	mu      sync.Mutex
	timer   *time.Timer
	lines   []QuickLogLine
	size    int
	dropped bool
	emit    func([]QuickLogLine)
}

func (b *quickLogBuffer) append(level, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer == nil {
		b.timer = time.AfterFunc(50*time.Millisecond, b.flush)
	}
	for len(b.lines) > 0 && (len(b.lines) >= 200 || b.size+len(text) > 128<<10) {
		b.size -= len(b.lines[0].Text)
		b.lines[0] = QuickLogLine{}
		b.lines = b.lines[1:]
		b.dropped = true
	}
	b.lines = append(b.lines, QuickLogLine{Level: level, Text: text, Time: time.Now().Format("15:04:05")})
	b.size += len(text)
}

func (b *quickLogBuffer) flush() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
		b.timer = nil
	}
	if len(b.lines) == 0 {
		return
	}
	if b.dropped {
		b.lines = append([]QuickLogLine{{Time: b.lines[0].Time, Level: "warn", Text: "输出过快，仅显示最近的记录"}}, b.lines...)
	}
	b.emit(b.lines)
	b.lines = nil
	b.size, b.dropped = 0, false
}

// Preserve strings verbatim. Objects use JS JSON semantics; a cycle or
// throwing toJSON should not turn a debugging statement into a script error.
func quickLogText(stringify goja.Callable, values []goja.Value) string {
	var buf strings.Builder
	for i, v := range values {
		if i > 0 {
			buf.WriteByte(' ')
		}
		text := "[无法序列化]"
		if _, ok := v.(*goja.Object); ok {
			if encoded, err := stringify(goja.Undefined(), v); err == nil && !goja.IsUndefined(encoded) {
				text = encoded.String()
			}
		} else {
			text = v.String()
		}
		if buf.Len()+len(text) > maxQuickLogBytes {
			if limit := maxQuickLogBytes - buf.Len(); limit > 0 {
				buf.WriteString(strings.ToValidUTF8(text[:limit], ""))
			}
			buf.WriteString("… [已截断]")
			break
		}
		buf.WriteString(text)
	}
	return buf.String()
}

func (c quickCall) isLog() bool { return c.Op == "log" || c.Op == "warn" || c.Op == "error" }
