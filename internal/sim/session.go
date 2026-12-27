// Package sim is an in-process terminal fixture. No sockets or shell execution.
package sim

import (
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"
)

const limit = 65536

type Session struct {
	offered   *Client // all control fields are protected by Manager.mu
	borrowed  bool
	paused    bool
	id        string
	owner     *Client // guarded by Manager.mu
	interact  sync.Mutex
	snapshot  Screen
	hasScreen bool
	mu        sync.Mutex
	line      []rune
	history   []rune
	rev       int
	ticks     int
	esc       bool
	control   bool
	cr        bool
}

func (s *Session) prompt() string {
	id := s.id
	if id == "" {
		id = "lab-01"
	}
	return "\x1b[36m" + id + "\x1b[0m> "
}

type Observation struct {
	Output    string `json:"new_output"`
	Revision  int    `json:"revision"`
	Truncated bool   `json:"truncated"`
}

func (s *Session) append(text string) {
	r := []rune(text)
	s.rev += len(r)
	s.history = append(s.history, r...)
	if len(s.history) > limit {
		s.history = s.history[len(s.history)-limit:]
	}
}

func (s *Session) init() {
	if s.rev == 0 {
		s.append("\x1b[1;37mWeTerm  /  local simulator\x1b[0m\r\nType help for commands. No real device connected.\r\n\r\n" + s.prompt())
	}
}

// Exchange serializes keystrokes and observations; revisions count Unicode code points.
func (s *Session) Exchange(input string, since int) Observation {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exchange(input, since)
}

func (s *Session) exchange(input string, since int) Observation {
	s.init()
	for _, r := range input {
		if s.control {
			if r >= 0x40 && r <= 0x7e {
				s.control = false
			}
			continue
		}
		if s.esc {
			s.esc = false
			s.control = r == '[' || r == 'O'
			continue
		}
		skip := s.cr && r == '\n'
		s.cr = r == '\r'
		if skip {
			continue
		}
		switch r {
		case 27:
			s.esc = true
		case 3:
			s.line = nil
			s.ticks = 0
			s.append("^C\r\n" + s.prompt())
		case '\r', '\n':
			cmd := strings.TrimSpace(string(s.line))
			s.line = nil
			s.append("\r\n")
			switch cmd {
			case "":
			case "help":
				s.append("help   status   progress   clear   echo <text>\r\n")
			case "status":
				s.append("link  \x1b[32mUP\x1b[0m    mode  SIMULATED    中文回显正常\r\n")
			case "progress":
				s.ticks = 1
				s.append("Progress   0%")
				continue
			case "clear":
				s.append("\x1b[2J\x1b[H")
			default:
				if strings.HasPrefix(cmd, "echo ") {
					s.append(cmd[5:] + "\r\n")
				} else {
					s.append("Unknown simulation command. Type help.\r\n")
				}
			}
			s.append(s.prompt())
		case 8, 127:
			if len(s.line) > 0 {
				s.line = s.line[:len(s.line)-1]
				s.append("\r\x1b[2K" + s.prompt() + string(s.line))
			}
		default:
			if r >= 32 && len(s.line) < 512 && utf8.ValidRune(r) {
				s.line = append(s.line, r)
				s.append(string(r))
			}
		}
	}
	start := s.rev - len(s.history)
	lost := since < start || since > s.rev
	if lost {
		since = start
	}
	return Observation{string(s.history[since-start:]), s.rev, lost}
}

// Tick emulates asynchronous remote output, independent of the UI request loop.
func (s *Session) Tick() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ticks == 0 {
		return false
	}
	s.append(fmt.Sprintf("\rProgress %3d%%", s.ticks*10))
	s.ticks++
	if s.ticks > 10 {
		s.ticks = 0
		s.append("\r\nDone\r\n" + s.prompt() + string(s.line))
	}

	return true
}
