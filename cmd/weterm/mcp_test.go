package main

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"weterm.local/weterm/internal/sim"
)

func TestMCPStreamableHTTP(t *testing.T) {
	handler, detach := newDeviceHTTP(&networkTabs{}, func() {})
	defer detach()
	server := httptest.NewServer(handler)
	defer server.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "http-test", Version: "1"}, nil)
	session, err := client.Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: server.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	want := []string{"close", "interact", "list_sessions", "open", "release_session"}
	if !slices.Equal(names, want) {
		t.Fatalf("HTTP tools/list: got %v, want %v", names, want)
	}
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_sessions", Arguments: map[string]any{}})
	if err != nil || result.IsError {
		t.Fatalf("HTTP tools/call: result=%v err=%v", result, err)
	}
	result, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "list_sessions", Arguments: map[string]any{
		"limit": 10, "offset": 0, "include_hidden": true,
	}})
	if err != nil || result.IsError {
		t.Fatalf("list_sessions rejected unknown arguments: result=%v err=%v", result, err)
	}
	result, err = session.CallTool(t.Context(), &mcp.CallToolParams{Name: "open", Arguments: map[string]any{
		"host": 42, "protocol": "telnet",
	}})
	if err != nil || !result.IsError {
		t.Fatalf("open accepted an invalid declared argument type: result=%v err=%v", result, err)
	}
}

func TestMCPDelayedScreenAndNoReplay(t *testing.T) {
	var m sim.Manager
	notified := 0
	s := labServer{m.NewClient(), func() {}, func(string) { notified++ }}
	zero := 0
	_, first, err := s.open(t.Context(), nil, openArgs{WaitMS: &zero})
	if err != nil || !first.Pending || first.Screen != "" || !strings.Contains(first.Output, first.ID) {
		t.Fatal(first, err)
	}
	grid := sim.Screen{Revision: first.Revision, Rows: 1, Cols: 80, Text: "old"}
	if _, err := m.Publish(first.ID, grid); err != nil {
		t.Fatal(err)
	}
	text, enter := "echo once", "Enter"
	args := interactArgs{ID: first.ID, Since: &first.Revision, WaitMS: &zero, Actions: []action{{Text: &text}, {Key: &enter}}}
	_, sent, err := s.interact(t.Context(), nil, args)
	if err != nil || sent.Screen != "" || !sent.Pending || !strings.Contains(sent.Output, "\r\nonce\r\n") {
		t.Fatal("exposed stale screen or lost output", sent, err)
	}
	grid.Revision, grid.Text = sent.Revision, "new"
	if _, err := m.Publish(first.ID, grid); err != nil {
		t.Fatal(err)
	}
	args.Since = &sent.Revision
	args.Actions = []action{}
	_, next, err := s.interact(t.Context(), nil, args)
	if err != nil || next.Pending || next.Screen != "new" || next.Output != "" || next.Revision != sent.Revision || notified != 1 {
		t.Fatal("read-only retry repeated input", next, err)
	}
}

func TestMCPValidateBeforeWrite(t *testing.T) {
	var m sim.Manager
	s := labServer{m.NewClient(), func() {}, func(string) { t.Fatal("invalid input written") }}
	zero, bad := 0, 30001
	_, first, err := s.open(t.Context(), nil, openArgs{WaitMS: &zero})
	if err != nil {
		t.Fatal(err)
	}
	text, key := "progress", "Enter"
	valid := []action{{Text: &text}, {Key: &key}}
	for _, in := range []interactArgs{
		{Actions: valid, Since: &bad},
		{Actions: valid, WaitMS: &bad},
		{Actions: valid, QuietMS: &bad},
		{Actions: []action{{Text: &text, Key: &key}}},
		{Actions: []action{{Text: &text}, {}}},
	} {
		in.ID = first.ID
		if _, _, err := s.interact(t.Context(), nil, in); err == nil {
			t.Fatal("expected validation error")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := s.interact(ctx, nil, interactArgs{ID: first.ID, Actions: valid}); err == nil {
		t.Fatal("expected cancellation")
	}
	if changed := m.Tick(); len(changed) > 0 {
		t.Fatal("progress was started")
	}
}

func TestMCPDetachReleasesOnlyOwnTabs(t *testing.T) {
	var m sim.Manager
	a, b := m.NewClient(), m.NewClient()
	id, err := a.Open()
	if err != nil {
		t.Fatal(err)
	}
	other, err := b.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Exchange(id, "status\r", 0); err == nil {
		t.Fatal("manual input should be blocked")
	}
	_, release, err := a.Begin(id, "echo retained\r", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, _, err := a.Begin(id, "", nil); err == nil {
		t.Fatal("concurrent interaction accepted")
	}
	a.Detach()
	if _, _, _, err := a.Read(id, 0, true); err == nil {
		t.Fatal("detached read accepted")
	}
	if _, _, err := b.Begin(id, "", nil); err == nil {
		t.Fatal("different client accessed detached tab")
	}
	if _, err := m.Exchange(other, "help\r", 0); err == nil {
		t.Fatal("other tab released")
	}
	out, err := m.Exchange(id, "status\r", 0)
	if err != nil || !strings.Contains(out.Output, "retained") || !strings.Contains(out.Output, "SIMULATED") {
		t.Fatal("manual resume lost terminal state", out, err)
	}
}
