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

	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"weterm.local/weterm/internal/ftp"
	"weterm.local/weterm/internal/sim"
)

// A session owns one simulator identity, not one per HTTP request. Never
// create a peer for discovery, an invalid request or a failed handshake.
func withLab[I, O any](resolve func(*mcp.ServerSession) *labServer, call func(*labServer, context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error)) func(context.Context, *mcp.CallToolRequest, I) (*mcp.CallToolResult, O, error) {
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

func newLabHTTP(m *sim.Manager, changed func(), output func(string)) (http.Handler, func()) {
	var mu sync.Mutex
	peers := make(map[*mcp.ServerSession]*labServer)
	attach := func(ss *mcp.ServerSession) *labServer {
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
		p := &labServer{m.NewClient(), changed, output}
		peers[ss] = p
		mu.Unlock()
		go func() {
			_ = ss.Wait()
			mu.Lock()
			current := peers[ss]
			delete(peers, ss)
			mu.Unlock()
			if current != nil {
				current.client.Detach()
				changed()
			}
		}()
		changed()
		return p
	}
	srv := labTools(&mcp.ServerOptions{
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
			p.client.Detach()
			go ss.Close()
		}
	}
}

func bearerAuth(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := r.Header.Values("Authorization")
		if token == "" || len(headers) != 1 || subtle.ConstantTimeCompare([]byte(headers[0]), []byte("Bearer "+token)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="WeTerm"`)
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
		if r.URL.Path != "/mcp" {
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
	URLs   []string `json:"urls"`
}

func (b *WeTermBridge) MCPReady() bool { b.mcpMu.Lock(); defer b.mcpMu.Unlock(); return b.mcp != nil }
func (b *WeTermBridge) GetAgentAccess() AgentAccess {
	b.mcpMu.Lock()
	defer b.mcpMu.Unlock()
	s := b.mcp
	if s == nil {
		return AgentAccess{URLs: []string{}}
	}
	port := strconv.Itoa(s.listener.Addr().(*net.TCPAddr).Port)
	url := func(ip string) string { return "http://" + net.JoinHostPort(ip, port) + "/mcp" }
	a := AgentAccess{Ready: true, Remote: s.remote, URLs: []string{url("127.0.0.1")}}
	if s.remote && !b.testWindow {
		addresses, _ := ftp.Addresses()
		for _, addr := range addresses {
			ip := net.ParseIP(addr.IP)
			if ip.To4() != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
				a.URLs = append(a.URLs, url(ip.String()))
			}
		}
		if len(a.URLs) > 1 {
			a.URLs = a.URLs[1:]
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

func agentAddress(remote, test bool) string {
	if test {
		return "127.0.0.1:0"
	}
	if remote {
		return "0.0.0.0:8765"
	}
	return "127.0.0.1:8765"
}

// Called with mcpMu held. Rebinding is needed only on a mode or token change.
func (b *WeTermBridge) listenMCPLocked(remote bool, token string) error {
	if remote && token == "" {
		return errors.New("缺少远程访问令牌")
	}
	addr := agentAddress(remote, b.testWindow || b.smoke)
	l, err := net.Listen("tcp4", addr)
	if err != nil {
		return fmt.Errorf("MCP 监听失败：%w", err)
	}
	handler, detach := newLabHTTP(&b.sessions, b.mcpTabsChanged, b.mcpOutput)
	srv := &http.Server{Handler: agentHandler(handler, remote, token), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 45 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	s := &mcpService{srv, l, detach, remote, token}
	b.mcp = s
	go func() {
		if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
			log.Printf("MCP HTTP unavailable: %v", err)
			b.mcpMu.Lock()
			current := b.mcp == s
			if current {
				b.stopMCPLocked()
			}
			b.mcpMu.Unlock()
			if current && b.mcpTabsChanged != nil {
				b.mcpTabsChanged()
			}
		}
	}()
	return nil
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
