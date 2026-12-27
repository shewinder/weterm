package main

import (
	"context"
	"errors"
	"net"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"weterm.local/weterm/internal/ftp"
)

func (b *WeTermBridge) FTPAddresses() ([]ftp.Address, error) { return ftp.Addresses() }
func (b *WeTermBridge) FTPStatus() ftp.Status                { return b.ftp.Snapshot() }
func (b *WeTermBridge) FTPFiles() ([]ftp.File, error)        { return b.ftp.Files() }
func (b *WeTermBridge) FTPPassword() string                  { return b.ftp.Password() }
func (b *WeTermBridge) StopFTP()                             { b.ftp.Stop() }

func (b *WeTermBridge) StartFTP(c ftp.Config) error {
	if b.smoke && b.smokeDir != "" && c.Directory == b.smokeDir && c.IP == "127.0.0.1" && !c.Upload {
		// Ignore the form port in the isolated smoke window. Only an empty
		// read-only fixture on a loopback high port may be served here.
		ln, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return err
		}
		c.Port = ln.Addr().(*net.TCPAddr).Port
		ln.Close()
		return b.ftp.Start(c)
	}
	if b.testWindow {
		return errors.New("自动化测试窗口不允许对外提供 FTP 服务")
	}
	return b.ftp.Start(c)
}

func (b *WeTermBridge) LocalIP(id string) string {
	if t := b.network.lookup(id); t != nil {
		return t.LocalIP()
	}
	return ""
}

func (b *WeTermBridge) ChooseFTPDirectory(ctx context.Context) (string, error) {
	if b.testWindow {
		return b.smokeDir, nil
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Directory: true, Title: "选择专用 FTP 交换目录",
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (b *WeTermBridge) OpenFTPDirectory() error {
	dir := b.ftp.Snapshot().Config.Directory
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return errors.New("当前共享目录不存在")
	}
	return mygo.Shell.OpenPath(dir)
}

func (b *WeTermBridge) CopyFTPPassword() error {
	password := b.ftp.Password()
	if password == "" {
		return errors.New("FTP 服务未启动")
	}
	return mygo.Clipboard.Write(transfer.TextData(password), mygo.ClipboardOptions{Concealed: true})
}
