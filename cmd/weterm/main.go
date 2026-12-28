package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/ftp"
	"weterm.local/weterm/internal/localpipe"
	"weterm.local/weterm/internal/sim"
)

//go:embed frontend/dist
var assets embed.FS
var outputReady = mygo.NewEvent[string]("output-ready")
var tabsChanged = mygo.NewEvent[bool]("tabs-changed")

type WeTermBridge struct {
	mcpSettingsDir string // Isolated storage for tests; the desktop uses the current user configuration directory.
	workspaceDir   string // Optional isolated workspace directory for tests.
	workspaceMu    sync.Mutex
	ftp            ftp.Service
	testWindow     bool
	smokeDir       string
	network        networkTabs
	sessions       sim.Manager
	smokeClient    *sim.Client
	smoke          bool
	mcpMu          sync.Mutex
	mcp            *mcpService
	mcpListenError string

	mcpTabsChanged func()
	done           chan string
}

func (b *WeTermBridge) SaveCredential(id, password string) error { return saveCredential(id, password) }
func (b *WeTermBridge) LoadCredential(id string) (string, error) { return loadCredential(id) }
func (b *WeTermBridge) DeleteCredential(id string) error         { return deleteCredential(id) }

func (b *WeTermBridge) Peers() []string { return append(b.network.peers(), b.sessions.Peers()...) }
func (b *WeTermBridge) Control(id, op, peer string) error {
	if strings.HasPrefix(id, "net-") {
		return b.network.control(id, op, peer)
	}
	return b.sessions.Control(id, op, peer)
}
func (b *WeTermBridge) ListSessions() []string { return b.sessions.List() }
func (b *WeTermBridge) Tabs() []sim.Tab        { return b.desktopTabs() }

func (b *WeTermBridge) CreateSession() string        { return b.sessions.Create() }
func (b *WeTermBridge) CloseSession(id string) error { return b.closeDesktop(id) }

func (b *WeTermBridge) Publish(id string, v sim.Screen) (int, error) {
	if strings.HasPrefix(id, "net-") {
		return b.network.publish(id, v)
	}
	return b.sessions.Publish(id, v)
}

func (b *WeTermBridge) SmokeMode() bool  { return b.smoke }
func (b *WeTermBridge) TestWindow() bool { return b.testWindow }
func (b *WeTermBridge) Report(result string) {
	if b.smoke {
		select {
		case b.done <- result:
		default:
		}
	}
}

func main() {
	web, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	mygo.SetFrontend(web)
	b := &WeTermBridge{smoke: len(os.Args) == 2 && os.Args[1] == "--smoke", done: make(chan string, 1)}

	if b.smoke {
		b.smokeClient = b.sessions.NewClient()
	}
	pipeTest := len(os.Args) == 2 && os.Args[1] == "--mcp-smoke"
	b.testWindow = pipeTest || b.smoke
	if b.smoke {
		dir, err := os.MkdirTemp("", "weterm-ftp-smoke-*")
		if err != nil {
			log.Fatal(err)
		}
		b.smokeDir = dir
		defer os.Remove(dir) // empty test directory only
	}
	mygo.Bind(b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stop := make(chan struct{})
	finished := make(chan string, 1)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "WeTerm", URL: "/", Width: 1220, Height: 800, MinWidth: 780, MinHeight: 560,
			BackgroundColor: "#101419", Hidden: b.smoke || pipeTest,
		})
		b.mcpTabsChanged = func() { _ = tabsChanged.Emit(win, true) }
		if !pipeTest {
			b.network.notify = func(id string) { _ = outputReady.Emit(win, id) }
			b.network.loopbackOnly = b.smoke
		}
		if err := b.restoreMCP(); err != nil {
			log.Printf("MCP HTTP unavailable: %v", err)
		}

		if pipeTest {
			pipe, pipeErr := localpipe.Listen(os.Getpid())
			if pipeErr == nil {
				go serveLab(ctx, pipe, &b.sessions, func() { _ = tabsChanged.Emit(win, true) }, func(id string) { _ = outputReady.Emit(win, id) })
			}
		}
		if pipeTest {
			time.AfterFunc(60*time.Second, mygo.App.Quit)
		}
		go func() {
			ticker := time.NewTicker(200 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					for _, id := range b.sessions.Tick() {
						if err := outputReady.Emit(win, id); err != nil {
							return
						}
					}
				}
			}
		}()
		if b.smoke {
			go func() {
				select {
				case result := <-b.done:
					finished <- result
				case <-time.After(20 * time.Second):
					finished <- "WebView2 timed out"
				}
				mygo.App.Quit()
			}()
		}
	})
	err = mygo.App.Run()
	b.stopMCP()
	close(stop)
	b.ftp.Close()
	b.network.shutdown()
	if err != nil {
		log.Fatal(err)
	}
	if b.smoke {
		select {
		case result := <-finished:
			log.Print(result)
			if result != "PASS" {
				os.Exit(1)
			}
		default:
			log.Fatal("closed early")
		}
	}
}
