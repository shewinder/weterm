package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/live"
)

type QuickCommand struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Body    string `json:"body"`
	Color   string `json:"color"`
	Enter   bool   `json:"enter"`
	Confirm bool   `json:"confirm"`
	Delay   int    `json:"delay"`
}

func (q QuickCommand) validate() error {
	if !credentialID.MatchString(q.ID) || strings.TrimSpace(q.Name) == "" || utf8.RuneCountInString(q.Name) > 64 || strings.IndexFunc(q.Name, unicode.IsControl) >= 0 ||
		(q.Kind != "text" && q.Kind != "js") || strings.TrimSpace(q.Body) == "" || len(q.Body) > 64<<10 || q.Delay < 0 || q.Delay > 10000 {
		return errors.New("快捷命令无效，请检查名称、内容（最多 64 KiB）和行间延时")
	}
	switch q.Color {
	case "default", "blue", "green", "orange", "red":
		return nil
	}
	return errors.New("无效的按钮颜色")
}

type QuickPrompt struct {
	Token string `json:"token"`
	Seq   int    `json:"seq"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

var quickPrompt = mygo.NewEvent[QuickPrompt]("quick-prompt")

type quickAnswer struct {
	value string
	ok    bool
}
type quickRun struct {
	token  string
	cancel context.CancelFunc
	// Only the active prompt accepts one reply. Guarded by networkTabs.mu.
	seq   int
	reply chan quickAnswer
}

func (b *WeTermBridge) StopQuick(id, token string) {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	if c := n.find(id); c != nil && c.quick != nil && c.quick.token == token {
		c.quick.cancel()
	}
}
func (b *WeTermBridge) AnswerQuick(id, token string, seq int, value string, ok bool) {
	n := &b.network
	n.mu.Lock()
	defer n.mu.Unlock()
	if c := n.find(id); c != nil && c.quick != nil {
		r := c.quick
		if r.token == token && r.seq == seq && r.reply != nil {
			r.reply <- quickAnswer{value, ok}
			r.reply = nil
		}
	}
}

// Reserve the exact connection for the entire run, including waits and dialogs.
// Reads, screen acknowledgments, stop and close never need to wait for the VM.
func (b *WeTermBridge) RunQuick(ctx context.Context, id, token string, q QuickCommand) error {
	if err := q.validate(); err != nil {
		return err
	}
	if !credentialID.MatchString(token) {
		return errors.New("无效的运行标识")
	}
	n := &b.network
	n.mu.Lock()
	c := n.find(id)
	if c == nil || c.grant != nil || c.writing || n.shuttingDown {
		n.mu.Unlock()
		return errors.New("会话已关闭、已委托或正在使用中")
	}
	cursor, closed := c.t.Position()
	if closed {
		n.mu.Unlock()
		return errors.New("会话已断开")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	run := &quickRun{token: token, cancel: cancel}
	c.quick = run
	c.writing = true
	n.mu.Unlock()
	defer func() { cancel(); n.mu.Lock(); c.quick = nil; c.writing = false; n.mu.Unlock() }()

	ask := func(kind, text string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		win := mygo.CallerWindow(ctx)
		if win == nil || len(text) > 8192 {
			return "", errors.New("无法显示快捷命令对话框")
		}
		reply := make(chan quickAnswer, 1)
		n.mu.Lock()
		run.seq++
		seq := run.seq
		run.reply = reply
		n.mu.Unlock()
		if err := quickPrompt.Emit(win, QuickPrompt{token, seq, kind, text}); err != nil {
			return "", err
		}
		select {
		case a := <-reply:
			if kind == "confirm" {
				return strconv.FormatBool(a.ok), nil
			}
			if !a.ok {
				cancel()
				return "", context.Canceled
			}
			if kind == "input" && (len(a.value) > 4096 || !singleLine(a.value)) {
				return "", errors.New("参数不能包含控制字符或换行")
			}
			return a.value, nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	s := quickSession{ctx: ctx, t: c.t, cursor: cursor, ask: ask,
		view: func(lineOnly bool) (string, error) { return n.quickView(ctx, c, lineOnly) },
	}
	vars := map[string]string{"host": c.host, "port": strconv.Itoa(c.port), "username": c.username, "local_ip": c.t.LocalIP()}
	if f := b.ftp.Snapshot(); f.Running {
		addr := f.Config.IP
		if addr == "0.0.0.0" {
			addr = vars["local_ip"]
		}
		vars["ftp_ip"] = addr
		vars["ftp_port"] = strconv.Itoa(f.Config.Port)
		vars["ftp_user"] = f.User
	}
	var err error
	yes := "true"
	if q.Confirm {
		yes, err = ask("confirm", fmt.Sprintf("在 %s:%d 执行「%s」？", c.host, c.port, q.Name))
	}
	if err == nil && yes == "true" {
		if q.Kind == "js" {
			if win := mygo.CallerWindow(ctx); win != nil {
				logs := &quickLogBuffer{emit: func(lines []QuickLogLine) {
					_ = quickOutput.Emit(win, QuickOutput{ID: id, Token: token, Name: q.Name, Lines: lines})
				}}
				s.print = logs.append
				defer logs.flush()
			}
			err = s.script(q.Body, vars)
		} else {
			err = s.plain(q, vars)
		}
	}
	if ctx.Err() == nil {
		return err
	}
	if _, closed := c.t.Position(); closed {
		return errors.New("快捷命令已中止：连接断开")
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("快捷命令超过 120 秒，已停止")
	}
	return nil // user stopped the run
}

type quickSession struct {
	print   func(level, text string)
	view    func(bool) (string, error)
	ctx     context.Context
	t       *live.Terminal
	cursor  int
	pending string
	ask     func(string, string) (string, error)
	sent    int
}

func singleLine(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) < 0 && !strings.ContainsAny(s, "\u2028\u2029")
}

var variable = regexp.MustCompile(`\{\{([^{}\r\n]*)\}\}`)

func (s *quickSession) plain(q QuickCommand, vars map[string]string) error {
	// Resolve everything before the first write. Never expand user input twice.
	if rest := variable.ReplaceAllString(q.Body, ""); strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		return errors.New("变量格式错误，请使用 {{变量名}}")
	}
	var out strings.Builder
	tail := 0
	for _, m := range variable.FindAllStringSubmatchIndex(q.Body, -1) {
		out.WriteString(q.Body[tail:m[0]])
		tail = m[1]
		key := strings.TrimSpace(q.Body[m[2]:m[3]])
		value, found := vars[key]
		if !found && strings.HasPrefix(key, "input:") && strings.TrimSpace(key[6:]) != "" {
			v, err := s.ask("input", strings.TrimSpace(key[6:]))
			if err != nil {
				return err
			}
			value = v
			vars[key] = v
		}
		if value == "" || !singleLine(value) {
			return fmt.Errorf("变量不可用：{{%s}}，请检查参数或 FTP 服务", key)
		}
		out.WriteString(value)
		if out.Len() > 65536 {
			return errors.New("展开后的命令过长")
		}
	}
	out.WriteString(q.Body[tail:])
	body := strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(out.String())
	body = strings.TrimRight(body, "\n")
	if q.Enter {
		body += "\n"
	}
	body = strings.ReplaceAll(body, "\n", "\r")
	if len(body) > 65536 {
		return errors.New("展开后的命令过长")
	}
	if q.Delay == 0 {
		return s.send(body)
	}
	for body != "" {
		i := strings.IndexByte(body, '\r')
		if i < 0 {
			return s.send(body)
		}
		if err := s.send(body[:i+1]); err != nil {
			return err
		}
		body = body[i+1:]
		if body != "" {
			if err := s.sleep(q.Delay); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *quickSession) sleep(ms int) error {
	select {
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return nil
	case <-s.ctx.Done():
		return s.ctx.Err()
	}
}
func (s *quickSession) send(text string) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	s.sent += len(text)
	if s.sent > 1<<20 || len(text) > 65536 {
		return errors.New("快捷命令发送量超限")
	}
	rev, offline := s.t.Position()
	if offline {
		return errors.New("会话已断开")
	}
	s.cursor = rev
	s.pending = ""
	d, err := s.t.Exchange(text, rev)
	if err != nil {
		return err
	}
	if d.Offline {
		return errors.New("会话已断开")
	}
	return nil
}

// Recognize a complete CLI prompt, not an arbitrary quiet period. For unusual
// prompts the script can supply a literal terminator instead.
var cliPrompt = regexp.MustCompile(`(?:^|\n)(?:<[^<>\n]{1,128}>|\[[^\[\]\n/?]{1,128}\]|[^\n]{0,160}[#$>])[ \t]*$`)
var escapes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[()][A-Za-z0-9]|[@-Z\\-_])`)

func cleanOutput(raw string) string {
	text := escapes.ReplaceAllString(raw, "")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	if !strings.ContainsRune(text, '\b') {
		return text
	}
	buf := []rune{}
	for _, r := range text {
		if r == '\b' {
			if len(buf) > 0 && buf[len(buf)-1] != '\n' {
				buf = buf[:len(buf)-1]
			}
		} else {
			buf = append(buf, r)
		}
	}
	return string(buf)
}
func (s *quickSession) wait(marker string, ms int) (string, error) {
	timer := time.NewTimer(time.Duration(ms) * time.Millisecond)
	defer timer.Stop()
	poll := time.NewTicker(25 * time.Millisecond)
	defer poll.Stop()
	var raw strings.Builder
	raw.WriteString(s.pending)
	s.pending = ""
	var changed time.Time
	var text string
	for {
		if err := s.ctx.Err(); err != nil {
			return "", err
		}
		d, err := s.t.Exchange("", s.cursor)
		if err != nil {
			return "", err
		}
		if d.Offline {
			return "", errors.New("会话已断开")
		}
		if d.Truncated || raw.Len()+len(d.Output) > 1<<20 {
			return "", errors.New("回显过长或被截断，已停止")
		}
		s.cursor = d.Revision
		if d.Output != "" || changed.IsZero() {
			changed = time.Now()
			raw.WriteString(d.Output)
			text = cleanOutput(raw.String())
			if marker != "" {
				if i := strings.Index(text, marker); i >= 0 {
					end := i + len(marker)
					s.pending = text[end:]
					return text[:end], nil
				}
			}
		}
		if marker == "" && time.Since(changed) >= 100*time.Millisecond && cliPrompt.MatchString(text) {
			return text, nil
		}
		select {
		case <-s.ctx.Done():
			return "", s.ctx.Err()
		case <-timer.C:
			return "", errors.New("等待设备回显超时，已停止")
		case <-poll.C:
		}
	}
}
