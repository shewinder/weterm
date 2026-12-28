package main

import (
	"bufio"
	"io"
	"net"
	"testing"
	"time"

	"weterm.local/weterm/internal/live"
)

func TestRememberedTelnetLogin(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	const id = "telnet-fixture"
	if err := b.SaveCredential(id, "fixture-only"); err != nil {
		t.Fatal(err)
	}
	password, err := b.LoadCredential(id)
	if err != nil || password != "fixture-only" {
		t.Fatal("credential round trip failed", err)
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	opts := live.Options{Protocol: "telnet", Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port,
		Encoding: "UTF-8", Enter: "CRLF", Username: "operator", Password: password}
	if _, err := b.ConnectManual(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	c, err := l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(3 * time.Second))
	reader := bufio.NewReader(c)
	for _, step := range []struct{ prompt, want string }{
		{"Login: ", "operator\r\n"}, {"\r\nPassword: ", "fixture-only\r\n"},
	} {
		if _, err := io.WriteString(c, step.prompt); err != nil {
			t.Fatal(err)
		}
		if line, err := reader.ReadString('\n'); err != nil || line != step.want {
			t.Fatal("unexpected response to", step.prompt, err)
		}
	}
	if err := b.DeleteCredential(id); err != nil {
		t.Fatal(err)
	}
	if value, err := b.LoadCredential(id); err != nil || value != "" {
		t.Fatal("forgotten password still available", err)
	}
}

func TestManualTabIsNotMCP(t *testing.T) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	b := &WeTermBridge{}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	id, e := b.ConnectManual(t.Context(), live.Options{Host: "127.0.0.1", Protocol: "telnet", Port: l.Addr().(*net.TCPAddr).Port, Encoding: "UTF-8", Enter: "CRLF"})
	if e != nil {
		t.Fatal(e)
	}
	c := b.sessions.NewClient()
	defer c.Detach()
	name, all := c.Visible()
	if len(b.Tabs()) != 1 || len(all) > 0 || b.Control(id, "offer", name) == nil || c.Claim(id) == nil || c.Close(id) == nil {
		t.Fatal("live tab crossed isolation boundary")
	}
	if _, _, e := c.Begin(id, "", nil); e == nil {
		t.Fatal("MCP accessed live session")
	}
	if e = b.CloseSession(id); e != nil || len(b.Tabs()) != 0 {
		t.Fatal(e)
	}
}
