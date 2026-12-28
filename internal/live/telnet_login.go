package live

import (
	"regexp"
	"strings"
	"time"
)

// Only the initial login exchange is eligible. Never retry a rejected login
// or respond to later prompts (e.g. changing a password or entering a mode).
type telnetLogin struct {
	user, password               string
	userPrompts, passwordPrompts []string
	tail                         string
	echo                         string
	timer                        *time.Timer
}

func matchesPrompt(line string, custom []string) bool {
	for _, prompt := range custom {
		if strings.EqualFold(line, strings.TrimSpace(prompt)) {
			return true
		}
	}
	return false
}

var (
	loginANSI      = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]`)
	userPrompt     = regexp.MustCompile(`(?i)^(?:user(?:\s*(?:name|id))?|login\s*name|(?:[\w.-]+\s+)?login|用户名|登录名)\s*[:：]$`)
	passwordPrompt = regexp.MustCompile(`(?i)^(?:password|密码|口令)\s*[:：]$`)
)

// Called with t.mu held. Keep a bounded, decoded line across TCP reads.
func (l *telnetLogin) next(output string) (reply string, done bool) {
	trimmed := strings.TrimRight(output, "\r\n")
	ended := len(trimmed) != len(output)
	output = trimmed
	if i := strings.LastIndexAny(output, "\r\n"); i >= 0 {
		l.tail = ""
		output = output[i+1:]
	}
	l.tail += output
	if len(l.tail) > 512 {
		return "", true
	}
	line := strings.TrimSpace(loginANSI.ReplaceAllString(l.tail, ""))
	if ended {
		l.tail = ""
	}
	isPassword := passwordPrompt.MatchString(line)
	switch {
	case strings.HasPrefix(strings.ToLower(line), "last login:"):
		return "", true
	case userPrompt.MatchString(line) || (!isPassword && matchesPrompt(line, l.userPrompts)):
		reply, l.user, l.tail = l.user, "", ""
		return reply, reply == "" || l.password == ""
	case isPassword || matchesPrompt(line, l.passwordPrompts):
		if l.user != "" {
			return "", true
		}
		return l.password, true
	case strings.HasSuffix(line, ">"), strings.HasSuffix(line, "#"), strings.HasSuffix(line, "$"):
		return "", true
	}
	return "", false
}

func (t *Terminal) cancelLoginLocked() {
	if t.login != nil {
		t.login.timer.Stop()
		t.login = nil
	}
}

func (t *Terminal) CancelLogin() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.cancelLoginLocked()
}

func (t *Terminal) answerLogin(output string) string {
	t.mu.Lock()
	login := t.login
	if login == nil {
		t.mu.Unlock()
		return output
	}
	// Some devices echo the password back one character at a time. Mask
	// that immediate echo before it reaches the scrollback or the WebView.
	if login.echo != "" {
		n := min(len(login.echo), len(output))
		if output[:n] == login.echo[:n] {
			login.echo = login.echo[n:]
			output = strings.Repeat("*", len([]rune(output[:n]))) + output[n:]
		} else {
			login.echo = ""
		}
		if login.echo == "" {
			t.cancelLoginLocked()
		}
		t.mu.Unlock()
		return output
	}
	reply, done := login.next(output)
	if reply == "" {
		if done {
			t.cancelLoginLocked()
		}
		t.mu.Unlock()
		return output
	}
	t.mu.Unlock()
	p, err := t.encodeInput(reply + "\r")
	// A manual keystroke or handoff while waiting for a write takes priority.
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	t.mu.Lock()
	if t.login != login {
		t.mu.Unlock()
		return output
	}
	if err != nil || (done && login.password == "") {
		t.cancelLoginLocked()
	} else if done {
		login.echo, login.password = login.password, ""
	}
	t.mu.Unlock()
	if err == nil {
		_ = t.sendLocked(p)
	}
	return output
}
