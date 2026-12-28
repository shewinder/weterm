package main

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAgentAuth(t *testing.T) {
	if agentAddress(true, false, defaultMCPPort) != "0.0.0.0:18765" || agentAddress(false, false, defaultMCPPort) != "127.0.0.1:18765" || agentAddress(true, true, 0) != "127.0.0.1:0" {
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

func TestAgentPortDefaults(t *testing.T) {
	b := &WeTermBridge{mcpSettingsDir: t.TempDir()}
	if a := b.GetAgentAccess(); a.Port != 18765 || a.Ready {
		t.Fatal(a)
	}
	path, err := b.mcpPreferencesPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{`{"remote":false}`, `{"port":0}`, `{"port":65536}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if a := b.GetAgentAccess(); a.Port != defaultMCPPort {
			t.Fatal(a)
		}
	}
}

func TestAgentPortChange(t *testing.T) {
	b := &WeTermBridge{testWindow: true, mcpSettingsDir: t.TempDir(), mcpTabsChanged: func() {}}
	defer b.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	local := b.GetAgentAccess()
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	for _, bad := range []int{-1, 0, 65536, port} {
		err := b.SetAgentPort(bad)
		if err == nil || (bad == port && !strings.Contains(err.Error(), "占用")) {
			t.Fatalf("port %d: %v", bad, err)
		}
		if a := b.GetAgentAccess(); !a.Ready || a.Port != local.Port {
			t.Fatal(a)
		}
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	if err := b.SetAgentPort(port); err != nil {
		t.Fatal(err)
	}
	check := func(remote bool, want int) {
		t.Helper()
		a := b.GetAgentAccess()
		if !a.Ready || a.Remote != remote || a.Port != want || a.Error != "" || len(a.URLs) != 1 || a.URLs[0] != "http://127.0.0.1:"+strconv.Itoa(want)+"/mcp" {
			t.Fatal(a)
		}
	}
	check(false, port)
	if err := b.SetRemoteAccess(true); err != nil {
		t.Fatal(err)
	}
	check(true, port)
	token := b.GetAgentToken()
	if err := b.SetAgentPort(local.Port); err != nil {
		t.Fatal(err)
	}
	check(true, local.Port)
	if token == "" || token != b.GetAgentToken() {
		t.Fatal("token changed on port update")
	}
	b.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	check(true, local.Port)
	if err := b.SetRemoteAccess(false); err != nil {
		t.Fatal(err)
	}
	check(false, local.Port)
	b.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	check(false, local.Port)
}

func TestAgentPortStartupConflict(t *testing.T) {
	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	port := occupied.Addr().(*net.TCPAddr).Port
	b := &WeTermBridge{testWindow: true, mcpSettingsDir: t.TempDir(), mcpTabsChanged: func() {}}
	defer b.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	free := b.GetAgentAccess().Port
	b.stopMCP()
	prefs := mcpPreferences{Port: port}
	token, err := prefs.token(false)
	if err != nil {
		t.Fatal(err)
	}
	prefs.Remote = true
	if err := b.writeMCPPreferences(prefs); err != nil {
		t.Fatal(err)
	}
	if err := b.restoreMCP(); err == nil {
		t.Fatal("expected conflict")
	}
	if a := b.GetAgentAccess(); a.Ready || !a.Remote || a.Port != port || !strings.Contains(a.Error, "占用") {
		t.Fatal(a)
	}
	if err := b.SetAgentPort(free); err != nil {
		t.Fatal(err)
	}
	if a := b.GetAgentAccess(); !a.Ready || !a.Remote || a.Port != free || a.Error != "" || b.GetAgentToken() != token {
		t.Fatal(a)
	}
	resp, err := http.Get(b.GetAgentAccess().URLs[0])
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatal("authentication missing after recovery")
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
	b := &WeTermBridge{mcpSettingsDir: dir, testWindow: true, mcpTabsChanged: func() {}}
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
	next := &WeTermBridge{testWindow: true, mcpSettingsDir: dir, mcpTabsChanged: func() {}}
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
