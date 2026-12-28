package main

import (
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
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
