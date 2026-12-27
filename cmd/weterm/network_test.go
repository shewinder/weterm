package main

import (
	"net"
	"testing"
	"weterm.local/weterm/internal/live"
)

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
