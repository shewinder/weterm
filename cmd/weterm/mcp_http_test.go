package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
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

func TestAgentAPIHelp(t *testing.T) {
	b := &WeTermBridge{testWindow: true, mcpSettingsDir: t.TempDir(), mcpTabsChanged: func() {}}
	defer b.stopMCP()
	if err := b.restoreMCP(); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	check := func(method, path, token string, want int) {
		t.Helper()
		base := strings.TrimSuffix(b.GetAgentAccess().URLs[0], "/mcp")
		req, err := http.NewRequest(method, base+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, resp.StatusCode, want)
		}
		if want == 405 && resp.Header.Get("Allow") != "GET" {
			t.Fatal("help must be read-only")
		}
		if want != 200 {
			return
		}
		var body json.RawMessage
		if resp.Header.Get("Content-Type") != "application/json" || json.NewDecoder(resp.Body).Decode(&body) != nil ||
			!bytes.Equal(body, bytes.TrimSpace(agentHelp)) {
			t.Fatal("expected JSON API help at", path)
		}
	}
	for _, path := range []string{"/api/v1", "/api/v1/", "/api/v1/help"} {
		check("GET", path, "", 200)
		check("POST", path, "", 405)
	}
	if err := b.SetRemoteAccess(true); err != nil {
		t.Fatal(err)
	}
	check("GET", "/api/v1", "", 200)
	check("GET", "/api/v1/help", "", 200)
	check("GET", "/api/v1/help", b.GetAgentToken(), 200)
	if len(b.Tabs()) != 0 || len(b.Peers()) != 0 {
		t.Fatal("help created a session")
	}
}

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

func TestRemoteAccessLoopbackPolicy(t *testing.T) {
	h := agentHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) }), true, "fixture")
	for _, path := range []string{"/mcp", "/api/v1/help", "/api/v1/sessions"} {
		for _, tc := range []struct {
			name, peer, local, header, value string
			want                             int
		}{
			{"local", "127.0.0.1:45123", "127.0.0.1", "", "", 204},
			{"local invalid token", "127.0.0.1:45123", "127.0.0.1", "Authorization", "Bearer wrong", 401},
			{"local origin", "127.0.0.1:45123", "127.0.0.1", "Origin", "http://example.test", 403},
			{"local cross site", "127.0.0.1:45123", "127.0.0.1", "Sec-Fetch-Site", "cross-site", 403},
			{"proxy", "127.0.0.1:45123", "127.0.0.1", "Forwarded", "for=192.0.2.9", 401},
			{"nonlocal listener", "127.0.0.1:45123", "192.0.2.1", "", "", 401},
			{"unknown listener", "127.0.0.1:45123", "", "", "", 401},
			{"invalid peer", "invalid", "127.0.0.1", "", "", 401},
			{"external peer", "192.0.2.9:45123", "127.0.0.1", "", "", 401},
			{"remote", "192.0.2.9:45123", "192.0.2.1", "", "", 401},
			{"spoofed header", "192.0.2.9:45123", "192.0.2.1", "X-Forwarded-For", "127.0.0.1", 401},
			{"authorized remote", "192.0.2.9:45123", "192.0.2.1", "Authorization", "Bearer fixture", 204},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18765"+path, nil)
				r.RemoteAddr = tc.peer
				if tc.local != "" {
					r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP(tc.local), Port: 18765}))
				}
				if tc.header != "" {
					r.Header.Set(tc.header, tc.value)
				}
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != tc.want {
					t.Fatalf("status %d, want %d", w.Code, tc.want)
				}
			})
		}
	}
}

func TestAgentAPI(t *testing.T) {
	opts, inputs, stop := deviceFixture(t, "telnet")
	defer close(stop)
	b := &WeTermBridge{mcpTabsChanged: func() {}}
	b.network.notify = func(string) {}
	defer b.network.shutdown()
	agent := b.network.attachAPI(func() {})
	defer agent.detach()
	mux := http.NewServeMux()
	mux.Handle("/api/v1/", newAgentAPI(agent))
	srv := httptest.NewServer(agentHandler(mux, true, "fixture-token"))
	defer srv.Close()
	client := &http.Client{Timeout: 3 * time.Second}
	call := func(method, path, body string, want int, out any) {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer fixture-token")
		if body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, resp.StatusCode, want)
		}
		if out != nil {
			if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
				t.Fatal(err)
			}
		}
	}
	call(http.MethodGet, "/api/v1/sessions", "", http.StatusOK, &deviceList{})
	var opened result
	call(http.MethodPost, "/api/v1/sessions", fmt.Sprintf(`{"host":%q,"protocol":"telnet","port":%d,"wait_ms":50,"extra":"ignored"}`, opts.Host, opts.Port), http.StatusOK, &opened)
	if opened.ID == "" || opened.State != "open" {
		t.Fatalf("open: %+v", opened)
	}
	if peers := b.Peers(); len(peers) != 0 {
		t.Fatalf("internal API identity leaked as MCP peer: %v", peers)
	}
	var listed deviceList
	call(http.MethodGet, "/api/v1/sessions", "", http.StatusOK, &listed)
	if len(listed.Sessions) != 1 || listed.Sessions[0].ID != opened.ID || !listed.Sessions[0].Managed {
		t.Fatalf("list: %+v", listed)
	}
	call(http.MethodPost, "/api/v1/sessions/"+opened.ID+"/interact", `{"actions":[{"line":"show status"}],"wait_ms":0,"unknown":true}`, http.StatusOK, &result{})
	select {
	case got := <-inputs:
		if got != "show status\r\n" {
			t.Fatalf("input %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("device did not receive input")
	}
	var timed result
	path := "/api/v1/sessions/" + opened.ID + "/interact"
	call(http.MethodPost, path, `{"actions":[{"line":"check"},{"expect":["确认完成"]},{"expect":["never"]},{"line":"blocked"}],"wait_ms":300,"quiet_ms":1}`, http.StatusOK, &timed)
	if timed.Stop != "timeout" || timed.Matched != "" || timed.Completed == nil || *timed.Completed != 2 || !strings.Contains(timed.Output, "确认完成") {
		t.Fatalf("timeout: %+v", timed)
	}
	select {
	case got := <-inputs:
		if got != "check\r\n" {
			t.Fatalf("unexpected input: %q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("missing input before expect")
	}
	var observed result
	call(http.MethodPost, path, fmt.Sprintf(`{"actions":[{"expect":["ready>"]}],"since":%d,"wait_ms":0}`, opened.Revision), http.StatusOK, &observed)
	if observed.Stop != "expect" || observed.Matched != "ready>" {
		t.Fatal(observed)
	}
	var stale result
	call(http.MethodPost, path, `{"actions":[{"expect":["ready>"]},{"line":"blocked"}],"wait_ms":0}`, http.StatusOK, &stale)
	if stale.Stop != "timeout" || stale.Completed == nil || *stale.Completed != 0 {
		t.Fatal(stale)
	}
	select {
	case got := <-inputs:
		t.Fatalf("sent after timeout: %q", got)
	case <-time.After(30 * time.Millisecond):
	}
	call(http.MethodPost, "/api/v1/sessions/"+opened.ID+"/release", "", http.StatusOK, &closed{})
	call(http.MethodGet, "/api/v1/sessions/"+opened.ID+"?wait_ms=0", "", http.StatusNotFound, nil)
	if _, err := b.Exchange(opened.ID, "manual", 0); err != nil {
		t.Fatalf("release did not restore desktop control: %v", err)
	}
	call(http.MethodDelete, "/api/v1/sessions/"+opened.ID, "", http.StatusBadRequest, nil)

	resp, err := client.Get(srv.URL + "/api/v1/sessions")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("local API status %d", resp.StatusCode)
	}
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/api/v1/sessions", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer fixture-token")
	req.Header.Set("Origin", "https://example.test")
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-origin status %d", resp.StatusCode)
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
	resp, err := http.Get(strings.TrimSuffix(b.GetAgentAccess().URLs[0], "/mcp") + "/api/v1/help")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal("local help unavailable after recovery", resp.StatusCode)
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
	// Exercise a real loopback MCP handshake both with and without a token.
	for _, transport := range []http.RoundTripper{http.DefaultTransport, agentTransport(token)} {
		c := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
		ss, err := c.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: transport}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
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
