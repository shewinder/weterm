package ftp

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, upload bool) (*Service, Preferences) {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := Preferences{Config: Config{IP: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, Directory: t.TempDir(), ReadOnly: !upload}}
	l.Close()
	s := new(Service)
	if err := s.Start(c); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, c
}

type control struct {
	*textproto.Conn
	t *testing.T
}

func (c control) reply(code int) string {
	c.t.Helper()
	_, text, err := c.ReadResponse(code)
	if err != nil {
		c.t.Fatal(err)
	}
	return text
}
func (c control) command(line string, code int) string {
	c.t.Helper()
	if err := c.PrintfLine("%s", line); err != nil {
		c.t.Fatal(err)
	}
	return c.reply(code)
}
func login(t *testing.T, s *Service, valid bool) control {
	t.Helper()
	v := s.Snapshot()
	conn, err := net.DialTimeout("tcp4", net.JoinHostPort(v.Config.IP, strconv.Itoa(v.Config.Port)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(8 * time.Second))
	t.Cleanup(func() { conn.Close() })
	c := control{textproto.NewConn(conn), t}
	c.reply(220)
	c.command("USER "+v.User, 331)
	if !valid {
		c.command("PASS incorrect", 530)
		return c
	}
	c.command("PASS "+s.Password(), 230)
	c.command("TYPE I", 200)
	return c
}
func (c control) passive() net.Conn {
	c.t.Helper()
	line := c.command("PASV", 227)
	var a, b int
	if _, err := fmt.Sscanf(line[strings.Index(line, "("):], "(127,0,0,1,%d,%d)", &a, &b); err != nil {
		c.t.Fatal(line, err)
	}
	conn, err := net.DialTimeout("tcp4", fmt.Sprintf("127.0.0.1:%d", a*256+b), time.Second)
	if err != nil {
		c.t.Fatal(err)
	}
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	c.t.Cleanup(func() { conn.Close() })
	return conn
}
func (c control) receive(cmd string) []byte {
	c.t.Helper()
	conn := c.passive()
	c.command(cmd, 150)
	p, e := io.ReadAll(conn)
	if e != nil {
		c.t.Fatal(e)
	}
	conn.Close()
	c.reply(226)
	return p
}
func TestPresetLogin(t *testing.T) {
	s, prefs := fixture(t, false)
	s.Stop()
	prefs.User, prefs.Password = "operator", "fixture-only-password"
	for range 2 {
		if err := s.Start(prefs); err != nil {
			t.Fatal(err)
		}
		if s.Snapshot().User != prefs.User || s.Password() != prefs.Password {
			t.Fatal("service ignored preset login")
		}
		login(t, s, false)
		login(t, s, true).command("QUIT", 221)
		s.Stop()
		if s.Snapshot().User != "" || s.Password() != "" {
			t.Fatal("active credentials retained after stop")
		}
	}
}

func TestReadOnly(t *testing.T) {
	s, cfg := fixture(t, false)
	p := filepath.Join(cfg.Directory, "image.bin")
	data := bytes.Repeat([]byte{0, 13, 10, 255, 3}, 32000)
	if err := os.WriteFile(p, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(cfg.Directory, "not-shared"), 0700); err != nil {
		t.Fatal(err)
	}
	login(t, s, false)
	c := login(t, s, true)
	listing := string(c.receive("LIST"))
	if !strings.Contains(listing, "image.bin") || strings.Contains(listing, "not-shared") {
		t.Fatal(listing)
	}
	if !bytes.Equal(c.receive("RETR image.bin"), data) {
		t.Fatal("changed content")
	}
	c.command("STOR denied.bin", 5)
	c.command("DELE image.bin", 5)
	c.command("MKD testdir", 5)
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
	files, err := s.Files()
	if err != nil || len(files) != 1 || files[0].Name != "image.bin" {
		t.Fatal(files, err)
	}
	v := s.Snapshot()
	if len(v.Tasks) != 1 || v.Tasks[0].State != "完成" || v.Tasks[0].Bytes != int64(len(data)) {
		t.Fatal(v.Tasks)
	}
	if strings.Contains(strings.Join(v.Log, ""), s.Password()) {
		t.Fatal("credential leaked to log")
	}
}
func TestUploadOverwrite(t *testing.T) {
	s, cfg := fixture(t, true)
	path := filepath.Join(cfg.Directory, "log.bin")
	if err := os.WriteFile(path, []byte("old file contents"), 0600); err != nil {
		t.Fatal(err)
	}
	c := login(t, s, true)
	d := c.passive()
	c.command("STOR log.bin", 150)
	data := bytes.Repeat([]byte{0, 255, 13, 10}, 65536)
	if _, err := d.Write(data); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		v := s.Snapshot()
		if len(v.Tasks) > 0 && v.Tasks[0].Bytes > 0 && v.Tasks[0].State == "传输中" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no progress")
		}
		time.Sleep(time.Millisecond * 10)
	}
	if visible, _ := s.Files(); len(visible) != 1 || visible[0].Name != "log.bin" {
		t.Fatal("existing file disappeared during upload", visible)
	}
	if old, err := os.ReadFile(path); err != nil || string(old) != "old file contents" {
		t.Fatal("existing file changed before upload completed", err, string(old))
	}
	d.Close()
	c.reply(226)
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("upload did not replace existing file", err, len(got))
	}
	replacement := c.passive()
	c.command("STOR log.bin", 150)
	if _, err := io.WriteString(replacement, "replacement"); err != nil {
		t.Fatal(err)
	}
	replacement.Close()
	c.reply(226)
	got, err = os.ReadFile(path)
	if err != nil || string(got) != "replacement" {
		t.Fatal("second upload did not replace file", err, string(got))
	}
	c.command("APPE log.bin", 5)
	c.command("QUIT", 221)
}
func TestActiveDownload(t *testing.T) {
	s, cfg := fixture(t, false)
	if err := os.WriteFile(filepath.Join(cfg.Directory, "a"), []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	c := login(t, s, true)
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	l.SetDeadline(time.Now().Add(5 * time.Second))
	port := l.Addr().(*net.TCPAddr).Port
	c.command(fmt.Sprintf("PORT 127,0,0,1,%d,%d", port/256, port%256), 200)
	c.command("RETR a", 150)
	d, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.SetDeadline(time.Now().Add(5 * time.Second))
	got, err := io.ReadAll(d)
	if err != nil || string(got) != "hello" {
		t.Fatal(err, string(got))
	}
	c.reply(226)
}

func TestConcurrentUploadsLastCompleteWins(t *testing.T) {
	s, cfg := fixture(t, true)
	first, second := login(t, s, true), login(t, s, true)
	a, b := first.passive(), second.passive()
	first.command("STOR shared.log", 150)
	second.command("STOR shared.log", 150)
	if _, err := io.WriteString(a, "first"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(b, "second"); err != nil {
		t.Fatal(err)
	}
	a.Close()
	first.reply(226)
	b.Close()
	if code, _, err := second.ReadResponse(0); err != nil || code != 226 {
		t.Fatalf("expected second publish to succeed, got %d: %v", code, err)
	}
	data, err := os.ReadFile(filepath.Join(cfg.Directory, "shared.log"))
	if err != nil || (string(data) != "first" && string(data) != "second") || s.Snapshot().Uploads != 2 {
		t.Fatal("completed upload was not published", err)
	}
}

func TestStopDuringUpload(t *testing.T) {
	s, cfg := fixture(t, true)
	old := s.Password()
	c := login(t, s, true)
	d := c.passive()
	c.command("STOR partial.bin", 150)
	d.Write([]byte("part"))
	s.Stop()
	d.Close()
	if _, _, err := c.ReadResponse(0); err == nil {
		t.Fatal("client not disconnected")
	}
	if s.Password() != "" || s.Snapshot().Running {
		t.Fatal("service still active")
	}
	files, err := os.ReadDir(cfg.Directory)
	if err != nil || len(files) != 0 {
		t.Fatal("partial upload left behind", files, err)
	}
	if v := s.Snapshot(); len(v.Tasks) != 1 || v.Tasks[0].State != "失败" {
		t.Fatal(v.Tasks)
	}
	if err := s.Start(cfg); err != nil {
		t.Fatal(err)
	}
	if s.Password() == old {
		t.Fatal("credential not rotated")
	}
	login(t, s, true)
}
func TestValidation(t *testing.T) {
	for _, name := range []string{"..", "/etc", "sub/file", `sub\file`, "file:stream", ".part", "a\rb", "name.", "COM1"} {
		if allowed(name) {
			t.Errorf("invalid name: %q", name)
		}
	}
	s, cfg := fixture(t, false)
	if s.Start(cfg) == nil {
		t.Fatal("second start accepted")
	}
	var other Service
	if other.Start(cfg) == nil {
		other.Close()
		t.Fatal("port conflict ignored")
	}
	cfg.IP = "0.0.0.0"
	if err := other.Start(cfg); err != nil {
		t.Fatal("wildcard listener rejected", err)
	}
	if got := other.Snapshot().Config.IP; got != "0.0.0.0" {
		t.Fatalf("wildcard bind status = %q", got)
	}
	other.Close()
}
