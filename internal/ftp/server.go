// Package ftp serves a user-selected, flat file exchange directory. It is
// independent of terminal sessions and is not registered with MCP.
package ftp

import (
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	server "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

type Config struct {
	IP        string `json:"ip"`
	Port      int    `json:"port"`
	Directory string `json:"directory"`
	ReadOnly  bool   `json:"-"` // Internal restriction for the smoke fixture only.
}

// Credentials are start parameters, never part of the status snapshot.
type Preferences struct {
	Config
	User      string `json:"user"`
	Password  string `json:"password"`
	AutoStart bool   `json:"autoStart"`
}

// Saving a preset does not require the VPN adapter or directory to be online.
func (p Preferences) Validate() error {
	if p.Port < 1 || p.Port > 65535 {
		return errors.New("控制端口必须在 1–65535 之间")
	}
	if p.IP != "" && net.ParseIP(p.IP).To4() == nil {
		return errors.New("请选择本地 IPv4 地址")
	}
	if p.Directory != "" && !validDirectory(p.Directory) {
		return errors.New("请选择本地专用共享目录，不能共享整个磁盘")
	}
	if strings.TrimSpace(p.User) != p.User || utf8.RuneCountInString(p.User) > 64 || strings.IndexFunc(p.User, unicode.IsControl) >= 0 {
		return errors.New("请检查 FTP 用户名，不能包含首尾空格或控制字符")
	}
	if utf8.RuneCountInString(p.Password) > 256 || strings.IndexFunc(p.Password, unicode.IsControl) >= 0 {
		return errors.New("FTP 密码最多 256 个字符，不能包含控制字符")
	}
	return nil
}

func validDirectory(path string) bool {
	dir := filepath.Clean(path)
	return filepath.IsAbs(dir) && !strings.HasPrefix(dir, `\\`) && filepath.Dir(dir) != dir
}

type Address struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

func Addresses() ([]Address, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	out := []Address{}
	for _, nic := range ifaces {
		if nic.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := nic.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ip, _, err := net.ParseCIDR(addr.String())
			if err != nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
				continue
			}
			out = append(out, Address{ip.String(), nic.Name})
		}
	}
	return out, nil
}

type Task struct {
	ID        int    `json:"id"`
	Direction string `json:"direction"`
	Name      string `json:"name"`
	Bytes     int64  `json:"bytes"`
	Total     int64  `json:"total"`
	Speed     int64  `json:"speed"`
	State     string `json:"state"`
	Remote    string `json:"remote"`
}
type Status struct {
	Running bool     `json:"running"`
	Config  Config   `json:"config"`
	User    string   `json:"user"`
	Clients int      `json:"clients"`
	Uploads int      `json:"uploads"`
	Tasks   []Task   `json:"tasks"`
	Log     []string `json:"log"`
}

// Service serializes lifecycle changes. Each start has its own driver, root,
// clients and task list so late callbacks cannot affect the next run.
type Service struct {
	mu      sync.Mutex
	current *driver
	closed  bool
}
type driver struct {
	settings  server.Settings
	root      *os.Root
	mu        sync.Mutex
	clients   map[uint32]server.ClientContext
	password  string
	status    Status
	server    *server.FtpServer
	next      int
	transfers sync.WaitGroup
}

func credential(n int) string {
	p := make([]byte, n)
	rand.Read(p)
	return hex.EncodeToString(p)
}

func (s *Service) Start(p Preferences) error {
	if err := p.Validate(); err != nil {
		return err
	}
	c := p.Config
	addrs, err := Addresses()
	if err != nil {
		return err
	}
	if c.IP != "0.0.0.0" && !slices.ContainsFunc(addrs, func(a Address) bool { return a.IP == c.IP }) {
		return errors.New("请选择已启用网卡的本地 IPv4 地址")
	}
	if c.Directory == "" {
		return errors.New("请选择本地专用共享目录")
	}
	c.Directory = filepath.Clean(c.Directory)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || (s.current != nil && s.current.active()) {
		return errors.New("服务已启动或应用正在退出")
	}
	root, err := os.OpenRoot(c.Directory)
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", net.JoinHostPort(c.IP, strconv.Itoa(c.Port)))
	if err != nil {
		root.Close()
		return fmt.Errorf("请检查端口占用与监听权限：%w", err)
	}
	user, password := p.User, p.Password
	if user == "" {
		user = "wt" + credential(3)
	}
	if password == "" {
		password = credential(8)
	}
	d := &driver{
		root: root, clients: make(map[uint32]server.ClientContext), password: password,
		status: Status{Running: true, Config: c, User: user, Tasks: []Task{}, Log: []string{}},
		settings: server.Settings{
			Listener: ln, PublicHost: c.IP,
			PassiveTransferPortRange: server.PortRange{Start: 50000, End: 50100},
			ActiveTransferPortNon20:  true,
			ActiveTransferLocalIPResolver: func(server.ClientContext) net.IP {
				if c.IP == "0.0.0.0" {
					return nil
				}
				return net.ParseIP(c.IP)
			},
			ActiveConnectionsCheck: server.IPMatchRequired,
			PasvConnectionsCheck:   server.IPMatchRequired,
			IdleTimeout:            180, ConnectionTimeout: 15,
			DisableSite: true, DisableMFMT: true,
			DefaultTransferType:    server.TransferTypeBinary,
			DisableASCIIConversion: true,
		},
	}
	d.server = server.NewFtpServer(d)
	if err = d.server.Listen(); err != nil {
		ln.Close()
		root.Close()
		return err
	}
	d.logLocked("已启动 · " + ln.Addr().String())
	s.current = d
	go func() {
		err := d.server.Serve()
		if err != nil {
			d.stop("监听异常，服务已停止")
		} else {
			d.stop("服务已停止")
		}
	}()
	return nil
}
func (d *driver) active() bool { d.mu.Lock(); defer d.mu.Unlock(); return d.status.Running }
func (s *Service) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current != nil {
		s.current.stop("服务已停止")
	}
}
func (s *Service) Close() { s.mu.Lock(); s.closed = true; s.mu.Unlock(); s.Stop() }
func (d *driver) stop(reason string) {
	d.mu.Lock()
	if !d.status.Running {
		d.mu.Unlock()
		return
	}
	d.status.Running = false
	d.password = ""
	d.status.User = ""
	d.logLocked(reason)
	clients := make([]server.ClientContext, 0, len(d.clients))
	for _, cc := range d.clients {
		clients = append(clients, cc)
	}
	d.mu.Unlock()
	// Close may synchronously call ClientDisconnected; never hold d.mu across it.
	_ = d.server.Stop()
	for _, cc := range clients {
		_ = cc.Close()
	}
	d.transfers.Wait()
	d.root.Close()
}
func (s *Service) Snapshot() Status {
	s.mu.Lock()
	d := s.current
	s.mu.Unlock()
	if d == nil {
		return Status{Log: []string{}, Tasks: []Task{}}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	v := d.status
	v.Tasks = slices.Clone(v.Tasks)
	v.Log = slices.Clone(v.Log)
	v.Clients = len(d.clients)
	return v
}
func (s *Service) Password() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return ""
	}
	d := s.current
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.password
}
func (d *driver) logLocked(msg string) {
	d.status.Log = append([]string{time.Now().Format("15:04:05") + "  " + msg}, d.status.Log...)
	if len(d.status.Log) > 100 {
		d.status.Log = d.status.Log[:100]
	}
}
func (d *driver) GetSettings() (*server.Settings, error) { return &d.settings, nil }
func (d *driver) GetTLSConfig() (*tls.Config, error)     { return nil, nil }
func peer(cc server.ClientContext) string {
	ip, _, _ := net.SplitHostPort(cc.RemoteAddr().String())
	return ip
}
func (d *driver) ClientConnected(cc server.ClientContext) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.status.Running || len(d.clients) >= 16 {
		return "", errors.New("unavailable")
	}
	d.clients[cc.ID()] = cc
	d.logLocked(peer(cc) + " 已连接")
	return "WinderShell temporary file exchange", nil
}
func (d *driver) ClientDisconnected(cc server.ClientContext) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.clients[cc.ID()]; ok {
		delete(d.clients, cc.ID())
		d.logLocked(peer(cc) + " 已断开")
	}
}
func (d *driver) AuthUser(cc server.ClientContext, user, password string) (server.ClientDriver, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.status.Running || user != d.status.User || subtle.ConstantTimeCompare([]byte(password), []byte(d.password)) != 1 {
		d.logLocked(peer(cc) + " 登录失败")
		return nil, errors.New("login failed")
	}
	d.logLocked(peer(cc) + " 已登录")
	// All unimplemented filesystem methods operate on an empty read-only FS,
	// never on the host. Only Stat, ReadDir and GetHandle reach the shared root.
	return &clientFS{Fs: afero.NewReadOnlyFs(afero.NewMemMapFs()), d: d, remote: peer(cc)}, nil
}

// The library creates wildcard passive listeners. Restrict accepted connections
// to the chosen local address in addition to its remote peer IP checks.
type dataListener struct {
	net.Listener
	ip string
}

func (l dataListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		host, _, _ := net.SplitHostPort(c.LocalAddr().String())
		if host == l.ip {
			return c, nil
		}
		c.Close()
	}
}
func (d *driver) WrapPassiveListener(l net.Listener) (net.Listener, error) {
	return dataListener{l, d.status.Config.IP}, nil
}
