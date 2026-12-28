package main

import (
	"embed"
	"io/fs"
	"log"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"weterm.local/weterm/internal/ftp"
	"weterm.local/weterm/internal/sessionview"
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
func (b *WeTermBridge) Peers() []string                          { return b.network.peers() }
func (b *WeTermBridge) Control(id, op, peer string) error        { return b.network.control(id, op, peer) }
func (b *WeTermBridge) Tabs() []sessionview.Tab                  { return b.desktopTabs() }
func (b *WeTermBridge) CloseSession(id string) error             { return b.closeDesktop(id) }
func (b *WeTermBridge) Publish(id string, v sessionview.Screen) (int, error) {
	return b.network.publish(id, v)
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
	b.testWindow = b.smoke
	if b.smoke {
		dir, err := os.MkdirTemp("", "weterm-ftp-smoke-*")
		if err != nil {
			log.Fatal(err)
		}
		b.smokeDir = dir
		defer os.Remove(dir) // empty test directory only
	}
	mygo.Bind(b)
	finished := make(chan string, 1)
	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "WeTerm", URL: "/", Width: 1220, Height: 800, MinWidth: 780, MinHeight: 560,
			BackgroundColor: "#101419", Hidden: b.smoke,
		})
		b.mcpTabsChanged = func() { _ = tabsChanged.Emit(win, true) }
		b.network.notify = func(id string) { _ = outputReady.Emit(win, id) }
		b.network.loopbackOnly = b.smoke
		if err := b.restoreMCP(); err != nil {
			log.Printf("MCP HTTP unavailable: %v", err)
		}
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
