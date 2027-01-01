package main

import (
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/dop251/goja"
)

type quickMatch struct {
	Index    int
	Matched  string
	Output   string
	TimedOut bool
}

func validateExpect(markers []string) error {
	if len(markers) == 0 || len(markers) > 32 {
		return errors.New("term.expect 需要 1 到 32 个匹配串")
	}
	total := 0
	for _, m := range markers {
		total += len(m)
		if m == "" || total > 4096 {
			return errors.New("term.expect 匹配串不能为空，合计最多 4096 字节")
		}
	}
	return nil
}

func jsPatterns(vm *goja.Runtime, value goja.Value) []string {
	a, ok := value.(*goja.Object)
	if !ok || a.ClassName() != "Array" {
		panic(vm.NewTypeError("term.expect 需要字符串数组"))
	}
	size := a.Get("length").ToInteger()
	if size < 1 || size > 32 {
		panic(vm.NewTypeError("term.expect 需要 1 到 32 个匹配串"))
	}
	markers := make([]string, size)
	for i := range markers {
		v, ok := a.Get(strconv.Itoa(i)).(goja.String)
		if !ok || v.Length() > 4096 {
			panic(vm.NewTypeError("term.expect 第 %d 项不是有效的匹配串", i+1))
		}
		markers[i] = v.String()
	}
	if err := validateExpect(markers); err != nil {
		panic(vm.NewTypeError("%s", err.Error()))
	}
	return markers
}

// wait, exec and expect read one stream. Only exec with no explicit marker
// uses prompt detection. A write starts a new stream at the output cursor.
func (s *quickSession) waitFor(markers []string, ms int) (quickMatch, error) {
	var deadline time.Time
	if ms != infiniteWait {
		deadline = time.Now().Add(time.Duration(ms) * time.Millisecond)
	}
	var raw strings.Builder
	raw.WriteString(s.pending)
	s.pending = ""
	var changed time.Time
	var text string
	for {
		if err := s.ctx.Err(); err != nil {
			return quickMatch{}, err
		}
		d, err := s.t.Exchange("", s.cursor)
		if err != nil {
			return quickMatch{}, err
		}
		if d.Offline {
			return quickMatch{}, errors.New("会话已断开")
		}
		if d.Truncated || raw.Len()+len(d.Output) > 1<<20 {
			return quickMatch{}, errors.New("回显过长或被截断，已停止")
		}
		s.cursor = d.Revision
		if d.Output != "" || changed.IsZero() {
			changed = time.Now()
			raw.WriteString(d.Output)
			text = cleanOutput(raw.String())
			if marker, rest := firstMatch(text, markers); marker != "" {
				s.pending = rest
				return quickMatch{Index: slices.Index(markers, marker), Matched: marker, Output: text[:len(text)-len(rest)]}, nil
			}
		}
		if len(markers) == 0 && time.Since(changed) >= 100*time.Millisecond && cliPrompt.MatchString(text) {
			return quickMatch{Output: text}, nil
		}
		interval := 25 * time.Millisecond
		if !deadline.IsZero() {
			interval = min(interval, time.Until(deadline))
			if interval <= 0 {
				return quickMatch{Index: -1, TimedOut: true, Output: text}, nil
			}
		}
		select {
		case <-s.ctx.Done():
			return quickMatch{}, s.ctx.Err()
		case <-time.After(interval):
		}
	}
}
