package main

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"strings"
	"testing"
	"time"
	"weterm.local/weterm/internal/sim"
)

// Exercise the real SDK handlers through two independent protocol sessions.
// Desktop side renders a deterministic one-row test grid; dev.ps1 -Smoke
// separately covers the real WebView, controls and packaged pipe transport.
func TestProtocolHandoff(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var m sim.Manager
	id := m.Create()
	if _, err := m.Exchange(id, "echo human-before\r", 0); err != nil {
		t.Fatal(err)
	}
	connect := func() *mcp.ClientSession {
		lab := &labServer{client: m.NewClient(), tabsChanged: func() {}, output: func(changed string) {
			d, err := m.Exchange(changed, "", 0)
			if err != nil {
				t.Error(err)
				return
			}
			_, err = m.Publish(changed, sim.Screen{Revision: d.Revision, Cols: 80, Rows: 1, Text: "ack"})
			if err != nil {
				t.Error(err)
			}
		}}
		st, ct := mcp.NewInMemoryTransports()
		go func() { defer lab.client.Detach(); _ = lab.server().Run(ctx, st) }()
		c, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, ct, nil)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	a := connect()
	defer a.Close()
	b := connect()
	defer b.Close()
	type args = map[string]any
	call := func(c *mcp.ClientSession, name string, in args, denied bool, out any) {
		t.Helper()
		r, err := c.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: in})
		if err != nil {
			t.Fatal(name, err)
		}
		if r.IsError != denied {
			t.Fatalf("%s: unexpected result %v", name, r.Content)
		}
		if out != nil {
			data, err := json.Marshal(r.StructuredContent)
			if err != nil {
				t.Fatal(err)
			}
			if err = json.Unmarshal(data, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var l sessionList
	call(a, "list_sessions", args{}, false, &l)
	peer := l.Client
	if peer == "" || len(l.Sessions) != 0 {
		t.Fatal(l)
	}
	control := func(op string) {
		t.Helper()
		if err := m.Control(id, op, peer); err != nil {
			t.Fatal(err)
		}
	}
	target := args{"session_id": id}
	control("offer")
	call(b, "list_sessions", args{}, false, &l)
	if len(l.Sessions) != 0 {
		t.Fatal("foreign offer visible")
	}
	call(b, "claim_session", target, true, nil)
	call(a, "list_sessions", args{}, false, &l)
	if len(l.Sessions) != 1 || !l.Sessions[0].Offered || l.Sessions[0].ID != id {
		t.Fatal(l)
	}
	call(a, "claim_session", target, false, nil)
	call(a, "close", target, true, nil)
	send := args{"session_id": id, "actions": []args{{"text": "echo via-sdk"}, {"key": "Enter"}}, "since": 0, "quiet_ms": 1}
	var v result
	call(a, "interact", send, false, &v)
	if !strings.Contains(v.Output, "human-before") || v.Screen != "ack" {
		t.Fatal(v)
	}
	control("pause")
	call(a, "interact", send, true, nil)
	control("resume")
	call(a, "interact", send, false, &v)
	control("recall")
	call(a, "interact", send, true, nil)
	call(a, "claim_session", target, true, nil)
	out, err := m.Exchange(id, "echo human-after\r", 0)
	if err != nil || strings.Count(out.Output, "via-sdk") != 4 || !strings.Contains(out.Output, "human-after") {
		t.Fatal(out, err)
	}
	control("offer")
	call(a, "claim_session", target, false, nil)
	call(a, "release_session", target, false, nil)
	call(a, "claim_session", target, true, nil)
}
