package sim

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDelta(t *testing.T) {
	s := new(Session)
	first := s.Exchange("", 0)
	o := s.Exchange("echo 你好\r\n", first.Revision)
	if strings.Count(o.Output, "你好") != 2 || strings.Count(o.Output, "lab-01") != 1 || o.Revision-first.Revision != utf8.RuneCountInString(o.Output) {
		t.Fatal(o)
	}
	if s.Exchange("", o.Revision).Output != "" {
		t.Fatal("duplicate")
	}
}
func TestProgress(t *testing.T) {
	s := new(Session)
	o := s.Exchange("progresx\x7fs\r", 0)
	for i := 0; i < 10; i++ {
		s.Tick()
	}
	if !strings.Contains(s.Exchange("", o.Revision).Output, "100%\r\nDone") {
		t.Fatal("lost output")
	}
}
func TestLimit(t *testing.T) {
	s := new(Session)
	s.append(strings.Repeat("界", limit+10))
	o := s.Exchange("", 0)
	if !o.Truncated || utf8.RuneCountInString(o.Output) != limit {
		t.Fatal("history limit")
	}
}

func TestCancel(t *testing.T) {
	s := new(Session)
	s.Exchange("progress\r", 0)
	if !s.Tick() {
		t.Fatal("did not start")
	}
	o := s.Exchange("\x03", 0)
	if s.Tick() || !strings.Contains(o.Output, "^C") {
		t.Fatal("cancel did not stop output")
	}
}
