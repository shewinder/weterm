package main

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/sys/windows"
	"weterm.local/weterm/internal/ftp"
)

// A session owns one agent identity, not one per HTTP request. Never
// create a peer for discovery, an invalid request or a failed handshake.
func withPeer[P, I, O any](resolve func(*mcp.ServerSession) *P, call func(*P, context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error)) func(context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, in I) (*mcp.CallToolResult, O, error) {
		var ss *mcp.ServerSession
		if req != nil {
			ss = req.Session
		}
		s := resolve(ss)
		if s == nil {
			var zero O
			return nil, zero, errors.New("MCP session unavailable; reconnect")
		}
		return call(s, ctx, req, in)
	}
}

func newDeviceHTTP(n *networkTabs, changed func()) (http.Handler, func()) {
	var mu sync.Mutex
	peers := make(map[*mcp.ServerSession]*deviceAgent)
	attach := func(ss *mcp.ServerSession) *deviceAgent {
		if ss == nil || ss.ID() == "" {
			return nil
		}
		mu.Lock()
		if peers == nil {
			mu.Unlock()
			return nil
		}
		if p := peers[ss]; p != nil {
			mu.Unlock()
			return p
		}
		p := n.attach(changed)
		peers[ss] = p
		mu.Unlock()
		go func() {
			_ = ss.Wait()
			mu.Lock()
			current := peers[ss]
			delete(peers, ss)
			mu.Unlock()
			if current != nil {
				current.detach()
				changed()
			}
		}()
		changed()
		return p
	}
	srv := deviceTools(&mcp.ServerOptions{
		// Tab ownership requires a stateful protocol revision.
		SupportedProtocolVersions: []string{"2025-11-25", "2025-06-18", "2025-03-26"},
		InitializedHandler:        func(_ context.Context, r *mcp.InitializedRequest) { attach(r.Session) },
	}, attach)
	h := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{JSONResponse: true, SessionTimeout: 15 * time.Minute})
	return h, func() {
		mu.Lock()
		old := peers
		peers = nil
		mu.Unlock()
		for ss, p := range old {
			p.detach()
			go ss.Close()
		}
	}
}

// Only direct loopback connections qualify. Host and forwarding headers
// cannot establish locality. Require a token for proxies and unknown peers.
func directLoopback(r *http.Request) bool {
	local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || local == nil || !local.IP.IsLoopback() {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return false
	}
	return len(r.Header.Values("Forwarded")) == 0 && len(r.Header.Values("X-Forwarded-For")) == 0 && len(r.Header.Values("X-Real-IP")) == 0
}

func bearerAuth(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := r.Header.Values("Authorization")
		// Still validate explicit credentials, including revoked tokens.
		if len(headers) == 0 && directLoopback(r) {
			next.ServeHTTP(w, r)
			return
		}
		if token == "" || len(headers) != 1 || subtle.ConstantTimeCompare([]byte(headers[0]), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="WinderShell"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Only native agents are supported. Never allow a web page to reach the
// local unauthenticated endpoint via a cross-origin browser request.
func agentHandler(next http.Handler, remote bool, token string) http.Handler {
	if remote {
		next = bearerAuth(token, next)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" && r.URL.Path != apiBase && !strings.HasPrefix(r.URL.Path, apiBase+"/") {
			http.NotFound(w, r)
			return
		}
		if len(r.Header.Values("Origin")) > 0 || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type mcpService struct {
	server   *http.Server
	listener net.Listener
	detach   func()
	remote   bool
	token    string
}

type AgentAccess struct {
	Ready  bool     `json:"ready"`
	Remote bool     `json:"remote"`
	Port   int      `json:"port"`
	Error  string   `json:"error"`
	URLs   []string `json:"urls"`
}

func (b *WeTermBridge) MCPReady() bool { b.mcpMu.Lock(); defer b.mcpMu.Unlock(); return b.mcp != nil }
func (b *WeTermBridge) GetAgentAccess() AgentAccess {
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	s := b.mcp
	if s == nil {
		prefs, _ := b.readMCPPreferences()
		return AgentAccess{Port: prefs.Port, Remote: prefs.Remote, Error: b.mcpListenError, URLs: []string{}}
	}
	port := s.listener.Addr().(*net.TCPAddr).Port
	url := func(ip string) string { return "http://" + net.JoinHostPort(ip, strconv.Itoa(port)) + "/mcp" }
	a := AgentAccess{Ready: true, Remote: s.remote, Port: port, URLs: []string{url("127.0.0.1")}}
	if s.remote && !b.testWindow {
		addresses, _ := ftp.Addresses()
		for _, addr := range addresses {
			ip := net.ParseIP(addr.IP)
			if ip.To4() != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
				a.URLs = append(a.URLs, url(ip.String()))
			}
		}
	}
	return a
}
func (b *WeTermBridge) GetAgentToken() string {
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	if b.mcp == nil || !b.mcp.remote {
		return ""
	}
	return b.mcp.token
}
func (b *WeTermBridge) SetRemoteAccess(remote bool) error {
	return b.updateMCP(remote, false)
}

func (b *WeTermBridge) ResetAgentToken() error {
	return b.updateMCP(true, true)
}

func agentAddress(remote, test bool, port int) string {
	host := "127.0.0.1"
	if remote && !test {
		host = "0.0.0.0"
	}
	return net.JoinHostPort(host, strconv.Itoa(port))
}

func (b *WeTermBridge) bindMCP(remote bool, port int) (net.Listener, error) {
	addr := agentAddress(remote, b.testWindow || b.smoke, port)
	l, err := net.Listen("tcp4", addr)
	switch {
	case errors.Is(err, windows.WSAEADDRINUSE):
		return nil, fmt.Errorf("MCP 端口 %d 已被占用，请更换端口或关闭占用程序", port)
	case errors.Is(err, windows.WSAEACCES):
		return nil, fmt.Errorf("系统不允许监听 MCP 端口 %d，请更换端口", port)
	case err != nil:
		return nil, fmt.Errorf("MCP 监听失败：%w", err)
	}
	return l, nil
}

func (b *WeTermBridge) listenMCPLocked(remote bool, token string, port int) error {
	if remote && token == "" {
		return errors.New("缺少远程访问令牌")
	}
	l, err := b.bindMCP(remote, port)
	if err != nil {
		b.mcpListenError = err.Error()
		return err
	}
	b.serveMCPLocked(l, remote, token)
	return nil
}

func (b *WeTermBridge) serveMCPLocked(l net.Listener, remote bool, token string) {
	b.mcpListenError = ""
	mcpHandler, detachMCP := newDeviceHTTP(&b.network, b.mcpTabsChanged)
	apiAgent := b.network.attachAPI(b.mcpTabsChanged)
	handler := http.NewServeMux()
	handler.Handle("/mcp", mcpHandler)
	api := newAgentAPI(apiAgent)
	handler.Handle(apiBase, api)
	handler.Handle(apiBase+"/", api)
	detach := func() { detachMCP(); apiAgent.detach() }
	srv := &http.Server{Handler: agentHandler(handler, remote, token), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	s := &mcpService{srv, l, detach, remote, token}
	b.mcp = s
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("MCP HTTP unavailable: %v", err)
			b.mcpMu.Lock()
			current := b.mcp == s
			if current {
				b.mcpListenError = "MCP 监听已停止，请重试"
				b.stopMCPLocked()
			}
			b.mcpMu.Unlock()
			if current && b.mcpTabsChanged != nil {
				b.mcpTabsChanged()
			}
		}
	}()
}
func (b *WeTermBridge) stopMCPLocked() {
	if s := b.mcp; s != nil {
		b.mcp = nil
		_ = s.listener.Close()
		_ = s.server.Close()
		s.detach()
	}
}
func (b *WeTermBridge) stopMCP() { b.mcpMu.Lock(); defer b.mcpMu.Unlock(); b.stopMCPLocked() }
