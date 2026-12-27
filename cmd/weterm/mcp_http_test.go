package main

import (
	"context"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"weterm.local/weterm/internal/sim"
)

func mcpHTTPHandler(m *sim.Manager, c func(), o func(string)) http.Handler {
	h, _ := newLabHTTP(m, c, o)
	return h
}
func TestAgentAuth(t *testing.T) {
	if agentAddress(true, false) != "0.0.0.0:8765" || agentAddress(false, false) != "127.0.0.1:8765" || agentAddress(true, true) != "127.0.0.1:0" {
		t.Fatal("bind address")
	}
	h := agentHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }), true, "fixture")
	for _, method := range []string{"POST", "GET", "DELETE"} {
		for _, tc := range []struct {
			auth, origin string
			want         int
		}{{"", "", 401}, {"Bearer invalid", "", 401}, {"Bearer fixture", "", 204}, {"Bearer fixture", "https://example.test", 403}} {
			r := httptest.NewRequest(method, "/mcp", nil)
			if tc.auth != "" {
				r.Header.Set("Authorization", tc.auth)
			}
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.want {
				t.Fatal(method, w.Code, tc.want)
			}
		}
	}
}

type agentTransport string

func (a agentTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	req := r.Clone(r.Context())
	req.Header.Set("Authorization", "Bearer "+string(a))
	return http.DefaultTransport.RoundTrip(req)
}
func TestAgentModes(t *testing.T) {
	dir := t.TempDir()
	b := &WeTermBridge{mcpSettingsDir: dir, testWindow: true, mcpTabsChanged: func() {}, mcpOutput: func(string) {}}
	defer b.stopMCP()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	set := func(remote bool) string {
		t.Helper()
		if err := b.SetRemoteAccess(remote); err != nil {
			t.Fatal(err)
		}
		a := b.GetAgentAccess()
		if !a.Ready || a.Remote != remote || len(a.URLs) != 1 {
			t.Fatal(a)
		}
		return a.URLs[0]
	}
	set(false)
	if b.GetAgentToken() != "" {
		t.Fatal("local token")
	}
	url := set(true)
	token := b.GetAgentToken()
	if len(token) < 40 {
		t.Fatal("token length")
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal(resp.StatusCode)
	}
	for i := 0; i < 2; i++ {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		ss, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: agentTransport(token)}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer ss.Close()
		for j := 0; j < 2; j++ {
			r, err := ss.CallTool(ctx, &mcp.CallToolParams{Name: "list_sessions", Arguments: map[string]any{}})
			if err != nil || r.IsError {
				t.Fatal(r, err)
			}
		}
	}
	if len(b.Peers()) != 2 {
		t.Fatal("expected two independent peers", b.Peers())
	}
	set(false)
	if len(b.Peers()) != 0 || b.GetAgentToken() != "" {
		t.Fatal("stale remote state")
	}
	set(true)
	if b.GetAgentToken() != token {
		t.Fatal("switching modes changed the token")
	}
	b.stopMCP()
	next := &WeTermBridge{testWindow: true, mcpSettingsDir: dir, mcpTabsChanged: func() {}, mcpOutput: func(string) {}}
	defer next.stopMCP()
	if err := next.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	if !next.GetAgentAccess().Remote || next.GetAgentToken() != token {
		t.Fatal("remote settings did not survive restart")
	}
	if err := next.ResetAgentToken(); err != nil {
		t.Fatal(err)
	}
	rotated := next.GetAgentToken()
	if rotated == token || len(rotated) != 43 {
		t.Fatal("explicit reset did not replace the token")
	}
	var client = http.Client{Transport: agentTransport(token), Timeout: 2 * time.Second}
	response, err := client.Get(next.GetAgentAccess().URLs[0])
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatal("old token not rejected")
	}
	if err := next.SetRemoteAccess(false); err != nil {
		t.Fatal(err)
	}
	next.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	if b.GetAgentAccess().Remote || b.GetAgentToken() != "" {
		t.Fatal("disabled state did not survive restart")
	}
	set(true)
	if b.GetAgentToken() != rotated {
		t.Fatal("new token did not persist across disable and restart")
	}
}
