// Package live provides SSH and Telnet transports for desktop terminals.
package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"golang.org/x/crypto/ssh"
	"golang.org/x/text/encoding/simplifiedchinese"
	textunicode "golang.org/x/text/encoding/unicode"
	"golang.org/x/text/transform"
	"weterm.local/weterm/internal/appdata"
)

type Options struct {
	Host            string   `json:"host"`
	Port            int      `json:"port"`
	Protocol        string   `json:"protocol"`
	Encoding        string   `json:"encoding"`
	Enter           string   `json:"enter"`
	Backspace       string   `json:"backspace"`
	TerminalType    string   `json:"terminalType"`
	UserPrompts     []string `json:"userPrompts,omitempty"`
	PasswordPrompts []string `json:"passwordPrompts,omitempty"`
	Username        string   `json:"username"`
	Password        string   `json:"password"`
	Fingerprint     string   `json:"fingerprint"`
	KeyPath         string   `json:"keyPath"`
	KeyPassword     string   `json:"keyPassword"`
	NoDefaultKeys   bool     `json:"-"`
	TrustHostKey    bool     `json:"trustHostKey,omitempty"`
}
type Terminal struct {
	conn      net.Conn
	tn        *telnet
	shell     *ssh.Session
	reader    io.Reader
	writer    io.Writer
	gbk       bool
	enter     string
	backspace byte
	login     *telnetLogin
	writeMu   sync.Mutex
	mu        sync.Mutex
	history   []rune
	revision  int
	closed    bool
	notify    func()
}

const historyLimit = 65536

func (t *Terminal) LocalIP() string {
	host, _, _ := net.SplitHostPort(t.conn.LocalAddr().String())
	return host
}

// RemoteIP uses the peer selected at dial time, including for SSH aliases.
func (t *Terminal) RemoteIP() string {
	if peer, ok := t.conn.RemoteAddr().(*net.TCPAddr); ok && len(peer.IP) > 0 {
		return peer.IP.String()
	}
	return ""
}

var hostTrustMu sync.Mutex

type HostKeyChangedError struct {
	Address string
	Old     string
	New     string
}

func (e *HostKeyChangedError) Error() string {
	return fmt.Sprintf("SSH 主机密钥已变化: address=%s old=%s new=%s", e.Address, e.Old, e.New)
}

func trustedHost(addr, actual, configured string, replace bool) error {
	dir, err := appdata.Dir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "known_hosts.json")
	hostTrustMu.Lock()
	defer hostTrustMu.Unlock()
	known := map[string]string{}
	if data, readErr := os.ReadFile(path); readErr == nil {
		_ = json.Unmarshal(data, &known)
	}
	old := configured
	if old == "" {
		old = known[addr]
	}
	if old != "" && old != actual && !replace {
		return &HostKeyChangedError{Address: addr, Old: old, New: actual}
	}
	if old == actual {
		return nil
	}
	known[addr] = actual
	if err := os.MkdirAll(filepath.Dir(path), 0700); err == nil {
		if data, marshalErr := json.Marshal(known); marshalErr == nil {
			_ = os.WriteFile(path, data, 0600)
		}
	}
	return nil
}

func (o Options) validate() error {
	if o.Host == "" || strings.ContainsAny(o.Host, "/\\@[]") || strings.IndexFunc(o.Host, unicode.IsSpace) >= 0 || o.Port < 1 || o.Port > 65535 {
		return errors.New("请检查主机名和端口（IPv6 不加方括号）")
	}
	if err := o.ValidateTerminalSettings(); err != nil {
		return err
	}
	switch o.Protocol {
	case "telnet":
		if o.Fingerprint != "" || o.KeyPath != "" || o.KeyPassword != "" {
			return errors.New("Telnet does not accept SSH key settings")
		}
		if strings.IndexFunc(o.Username, unicode.IsControl) >= 0 || strings.IndexFunc(o.Password, unicode.IsControl) >= 0 {
			return errors.New("Telnet 用户名和密码不能包含控制字符")
		}
	case "ssh":
		if o.Username == "" || (o.Password == "" && o.KeyPath == "" && (o.NoDefaultKeys || !hasDefaultKey())) || (o.Fingerprint != "" && (!strings.HasPrefix(o.Fingerprint, "SHA256:") || len(o.Fingerprint) != 50)) {
			return errors.New("请填写 SSH 用户名、密码或私钥，并检查已保存的主机指纹")
		}
	default:
		return errors.New("unsupported protocol")
	}
	return nil
}

// ValidateTerminalSettings also validates stored templates before they are applied.
func (o Options) ValidateTerminalSettings() error {
	switch {
	case o.Encoding != "UTF-8" && o.Encoding != "GBK":
		return errors.New("无效的字符编码")
	case o.Enter != "CRLF" && o.Enter != "CR" && o.Enter != "LF":
		return errors.New("无效的回车方式")
	case o.Backspace != "" && o.Backspace != "DEL" && o.Backspace != "BS":
		return errors.New("无效的退格方式")
	case o.TerminalType != "" && o.TerminalType != "vt100" && o.TerminalType != "xterm" && o.TerminalType != "vt220":
		return errors.New("无效的 SSH 终端类型")
	}
	for _, prompts := range [][]string{o.UserPrompts, o.PasswordPrompts} {
		if len(prompts) > 12 {
			return errors.New("每种登录提示最多 12 条")
		}
		for _, prompt := range prompts {
			if strings.TrimSpace(prompt) == "" || len(prompt) > 80 || strings.IndexFunc(prompt, unicode.IsControl) >= 0 {
				return errors.New("每条登录提示须为不超过 80 字节的非空单行文本")
			}
		}
	}
	for _, prompt := range o.UserPrompts {
		if matchesPrompt(strings.TrimSpace(prompt), o.PasswordPrompts) {
			return errors.New("用户名和密码提示不能相同")
		}
	}
	return nil
}
func defaultKeyPaths() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	base := filepath.Join(home, ".ssh")
	return []string{filepath.Join(base, "id_ed25519"), filepath.Join(base, "id_rsa"), filepath.Join(base, "id_ecdsa")}
}
func hasDefaultKey() bool {
	for _, path := range defaultKeyPaths() {
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}
func Connect(ctx context.Context, o Options, notify func()) (*Terminal, error) {
	if err := o.validate(); err != nil {
		return nil, err
	}
	host := o.Host
	if o.Protocol == "ssh" {
		var err error
		host, err = sshDestination(o.Host)
		if err != nil {
			return nil, err
		}
	}
	addr := net.JoinHostPort(host, strconv.Itoa(o.Port))
	d := net.Dialer{Timeout: 8 * time.Second}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	backspace := byte(0x7f)
	if o.Backspace == "BS" {
		backspace = 0x08
	}
	t := &Terminal{conn: conn, reader: conn, writer: conn, notify: notify, gbk: o.Encoding == "GBK", enter: map[string]string{"CRLF": "\r\n", "CR": "\r", "LF": "\n"}[o.Enter], backspace: backspace}
	if o.Protocol == "telnet" {
		t.tn = &telnet{cols: 80, rows: 24}
		t.reader = &tnReader{t}
		if o.Username != "" || o.Password != "" {
			t.mu.Lock()
			t.login = &telnetLogin{user: o.Username, password: o.Password, userPrompts: o.UserPrompts, passwordPrompts: o.PasswordPrompts}
			t.login.timer = time.AfterFunc(30*time.Second, t.CancelLogin)
			t.mu.Unlock()
		}
		return t, nil
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	conn.SetDeadline(time.Now().Add(12 * time.Second))
	if err := t.startSSH(addr, o); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return t, nil
}
func (t *Terminal) startSSH(addr string, o Options) error {
	pin := o.Fingerprint
	auth := make([]ssh.AuthMethod, 0, 2)
	if o.Password != "" {
		auth = append(auth, ssh.Password(o.Password))
	}
	keyPaths := []string{o.KeyPath}
	if o.KeyPath == "" && !o.NoDefaultKeys {
		keyPaths = defaultKeyPaths()
	}
	var keyErr error
	for _, path := range keyPaths {
		if path == "" {
			continue
		}
		key, err := os.ReadFile(path)
		if err != nil {
			keyErr = err
			continue
		}
		var signer ssh.Signer
		if o.KeyPassword != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(o.KeyPassword))
		} else {
			signer, err = ssh.ParsePrivateKey(key)
		}
		if err == nil {
			auth = append(auth, ssh.PublicKeys(signer))
			break
		}
		keyErr = err
	}
	if o.KeyPath != "" && len(auth) == 0 || o.KeyPath == "" && o.Password == "" && len(auth) == 0 {
		return fmt.Errorf("读取 SSH 私钥失败，请检查格式或私钥口令: %w", keyErr)
	}
	cfg := &ssh.ClientConfig{User: o.Username, Auth: auth, HostKeyCallback: func(host string, _ net.Addr, key ssh.PublicKey) error {
		actual := ssh.FingerprintSHA256(key)
		return trustedHost(host, actual, pin, o.TrustHostKey)
	}}
	c, ch, req, err := ssh.NewClientConn(t.conn, addr, cfg)
	if err != nil {
		return err
	}
	client := ssh.NewClient(c, ch, req)
	s, err := client.NewSession()
	if err != nil {
		return err
	}
	t.shell = s
	in, err := s.StdinPipe()
	if err != nil {
		return err
	}
	t.writer = in
	r, w := io.Pipe()
	s.Stdout = w
	s.Stderr = w
	t.reader = r
	terminalType := o.TerminalType
	if terminalType == "" {
		terminalType = "vt100"
	}
	if err = s.RequestPty(terminalType, 24, 80, ssh.TerminalModes{}); err != nil {
		return err
	}
	if err = s.Shell(); err != nil {
		return err
	}
	go func() { w.CloseWithError(s.Wait()); client.Close() }()
	return nil
}

type tnReader struct{ t *Terminal }

func (r *tnReader) Read(p []byte) (int, error) {
	for {
		n, err := r.t.conn.Read(p)
		data, reply := r.t.tn.decode(p[:n])
		if len(reply) > 0 {
			if e := r.t.send(reply); e != nil {
				return 0, e
			}
		}
		if len(data) > 0 || err != nil {
			return copy(p, data), err
		}
	}
}
func (t *Terminal) send(p []byte) error {
	if len(p) == 0 {
		return nil
	}
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	return t.sendLocked(p)
}
func (t *Terminal) sendLocked(p []byte) error {
	t.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	defer t.conn.SetWriteDeadline(time.Time{})
	n, err := t.writer.Write(p)
	if err == nil && n != len(p) {
		err = io.ErrShortWrite
	}
	if err != nil {
		t.Close()
		return fmt.Errorf("write failed; delivery unknown, do not resend: %w", err)
	}
	return nil
}
func (t *Terminal) Resize(cols, rows int) error {
	if cols < 1 || rows < 1 || cols > 65535 || rows > 65535 {
		return errors.New("invalid dimensions")
	}
	if t.tn != nil {
		return t.send(t.tn.resize(cols, rows))
	}
	return t.shell.WindowChange(rows, cols)
}
func (t *Terminal) appendOutput(p string) {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	r := []rune(p)
	t.history = append(t.history, r...)
	t.revision += len(r)
	if len(t.history) > historyLimit {
		t.history = t.history[len(t.history)-historyLimit:]
	}
	t.mu.Unlock()
	t.notify()
}
func (t *Terminal) Run() {
	var decoder transform.Transformer = textunicode.UTF8.NewDecoder()
	if t.gbk {
		decoder = simplifiedchinese.GBK.NewDecoder()
	}
	r := transform.NewReader(t.reader, decoder)
	buf := make([]byte, 8192)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			output := string(buf[:n])
			if t.tn != nil {
				output = t.answerLogin(output)
			}
			if output != "" {
				t.appendOutput(output)
			}
		}
		if err != nil {
			break
		}
	}
	t.Close()
	t.notify()
}
func (t *Terminal) Close() {
	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return
	}
	t.closed = true
	t.cancelLoginLocked()
	t.mu.Unlock()
	t.conn.Close()
	if r, ok := t.reader.(*io.PipeReader); ok {
		r.Close()
	}
}

type Delta struct {
	Output    string `json:"new_output"`
	Revision  int    `json:"revision"`
	Truncated bool   `json:"truncated"`
	Offline   bool   `json:"offline"`
}

// Position reads the output cursor without copying scrollback.
func (t *Terminal) Position() (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.revision, t.closed
}

func (t *Terminal) encodeInput(input string) ([]byte, error) {
	p := bytes.ReplaceAll([]byte(strings.ReplaceAll(input, "\r\n", "\r")), []byte("\r"), []byte(t.enter))
	if t.backspace == 0x08 {
		p = bytes.ReplaceAll(p, []byte{0x7f}, []byte{0x08})
	}
	if t.gbk {
		encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes(p)
		if err != nil {
			return nil, errors.New("输入含有 GBK 无法表示的字符，未发送")
		}
		p = encoded
	}
	if t.tn != nil {
		p = escape(p)
	}
	return p, nil
}

func (t *Terminal) Exchange(input string, since int) (Delta, error) {
	if input != "" {
		t.mu.Lock()
		closed := t.closed
		t.cancelLoginLocked()
		t.mu.Unlock()
		if closed {
			return Delta{Offline: true, Revision: since}, nil
		}
		p, err := t.encodeInput(input)
		if err != nil {
			return Delta{}, err
		}
		if err := t.send(p); err != nil {
			return Delta{}, err
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	start := t.revision - len(t.history)
	lost := since < start || since > t.revision
	if lost {
		since = start
	}
	return Delta{string(t.history[since-start:]), t.revision, lost, t.closed}, nil
}
