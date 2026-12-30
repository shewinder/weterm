package main

import (
	"bytes"
	"embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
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

func trayIcon() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 32, 32))
	draw.Draw(img, img.Bounds(), &image.Uniform{C: color.RGBA{R: 25, G: 33, B: 42, A: 255}}, image.Point{}, draw.Src)
	accent := color.RGBA{R: 91, G: 205, B: 180, A: 255}
	// A compact terminal-shaped W stays legible at notification-area sizes.
	for _, p := range [][2]int{{6, 8}, {7, 9}, {8, 10}, {9, 11}, {10, 12}, {11, 13}, {12, 14}, {13, 15}, {14, 14}, {15, 13}, {16, 12}, {17, 13}, {18, 14}, {19, 15}, {20, 14}, {21, 13}, {22, 12}, {23, 11}, {24, 10}, {25, 9}, {26, 8}} {
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				img.Set(p[0]+dx, p[1]+dy, accent)
			}
		}
	}
	var out bytes.Buffer
	if png.Encode(&out, img) != nil {
		return nil
	}
	return out.Bytes()
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == quickWorkerFlag {
		runQuickWorker()
		return
	}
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
		if err := b.restoreFTP(); err != nil {
			b.ftpStartupError = "FTP 自动启动失败：" + err.Error()
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "WeTerm", URL: "/", Width: 1220, Height: 800, MinWidth: 780, MinHeight: 560,
			BackgroundColor: "#101419", Hidden: b.smoke,
		})
		if !b.smoke {
			tray, trayErr := mygo.NewTray(mygo.TrayOptions{
				ID: "weterm.main", Icon: trayIcon(), ToolTip: "WeTerm",
				Menu: mygo.NewMenu([]*mygo.MenuItem{
					{Label: "打开 WeTerm", Click: func(*mygo.MenuItem, *mygo.Window) { win.Show() }},
					mygo.Separator(),
					{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
				}),
			})
			if trayErr != nil {
				log.Printf("系统托盘不可用：%v", trayErr)
			} else {
				tray.OnClick(func() { win.Show() })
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
