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

//go:embed resources/windershell.png
var appIcon []byte

const appName = "WinderShell"

var outputReady = mygo.NewEvent[string]("output-ready")
var tabsChanged = mygo.NewEvent[bool]("tabs-changed")

type WeTermBridge struct {
	mcpSettingsDir  string // Isolated storage for tests; the desktop uses the current user configuration directory.
	workspaceDir    string // Optional isolated workspace directory for tests.
	workspaceMu     sync.Mutex
	ftp             ftp.Service
	ftpStartupError string
	testWindow      bool
	smokeDir        string
	network         networkTabs
	smoke           bool
	mcpMu           sync.Mutex
	mcp             *mcpService
	mcpListenError  string
	mcpTabsChanged  func()
	done            chan string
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
	if len(os.Args) == 2 && os.Args[1] == quickWorkerFlag {
		runQuickWorker()
		return
	}
	smoke := len(os.Args) == 2 && os.Args[1] == "--smoke"
	if !smoke {
		mygo.App.SetName(appName)
		if !mygo.App.RequestSingleInstanceLock() {
			return
		}
	}
	web, err := fs.Sub(assets, "frontend/dist")
	if err != nil {
		log.Fatal(err)
	}
	mygo.SetFrontend(web)
	b := &WeTermBridge{smoke: smoke, done: make(chan string, 1)}
	b.testWindow = b.smoke
	if b.smoke {
		dir, err := os.MkdirTemp("", "windershell-ftp-smoke-*")
		if err != nil {
			log.Fatal(err)
		}
		b.smokeDir = dir
		defer os.Remove(dir) // empty test directory only
	}
	mygo.Bind(b)
	finished := make(chan string, 1)
	mygo.App.WhenReady(func() {
		if err := b.restoreFTP(); err != nil {
			b.ftpStartupError = "FTP 自动启动失败：" + err.Error()
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: appName, URL: "/", Width: 1220, Height: 800, MinWidth: 780, MinHeight: 560,
			BackgroundColor: "#101419", Hidden: b.smoke,
		})
		if err := win.SetIcon(appIcon); err != nil {
			log.Printf("窗口图标加载失败：%v", err)
		}
		if !b.smoke {
			showWindow := func() {
				win.Restore()
				win.Show()
			}
			mygo.App.OnSecondInstance(func([]string, string) { showWindow() })
			tray, trayErr := mygo.NewTray(mygo.TrayOptions{
				ID: "windershell.main", Icon: appIcon, ToolTip: appName,
				Menu: mygo.NewMenu([]*mygo.MenuItem{
					{Label: "打开 " + appName, Click: func(*mygo.MenuItem, *mygo.Window) { showWindow() }},
					mygo.Separator(),
					{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
				}),
			})
			if trayErr != nil {
				log.Printf("系统托盘不可用：%v", trayErr)
			} else {
				tray.OnClick(showWindow)
				win.OnClose(func(e *mygo.CloseEvent) {
					if !e.Quitting {
						e.PreventDefault()
						win.Hide()
					}
				})
				mygo.App.OnWindowAllClosed(func() {})
				mygo.App.OnQuit(func() { tray.Destroy() })
			}
		}
		b.mcpTabsChanged = func() { _ = tabsChanged.Emit(win, true) }
		b.network.notify = func(id string) { _ = outputReady.Emit(win, id) }
		b.network.loopbackOnly = b.smoke
		// Apply saved preferences before an Agent can open the first tab.
		if !b.smoke {
			if _, err := b.LoadWorkspace(); err != nil {
				log.Printf("Workspace: %v", err)
			}
		}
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
