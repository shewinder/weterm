package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"weterm.local/weterm/internal/ftp"
)

func (b *WeTermBridge) FTPAddresses() ([]ftp.Address, error) { return ftp.Addresses() }
func (b *WeTermBridge) FTPStatus() ftp.Status                { return b.ftp.Snapshot() }

var ftpImportProgress = mygo.NewEvent[ftp.ImportProgress]("ftp-import-progress")

func (b *WeTermBridge) FTPFiles(directory string) ([]ftp.File, error) {
	if b.ftp.Snapshot().Running {
		return b.ftp.Files()
	}
	if directory == "" || ((b.testWindow || b.smoke) && directory != b.smokeDir) {
		return []ftp.File{}, nil
	}
	return ftp.DirectoryFiles(directory)
}

// Local desktop only. Never redirect a pending drop to a different running share.
func (b *WeTermBridge) ImportFTPFile(ctx context.Context, directory, source, policy string) (string, error) {
	if b.testWindow || b.smoke {
		return "", os.ErrPermission
	}
	if status := b.ftp.Snapshot(); status.Running && status.Config.Directory != directory {
		return "", errors.New("FTP 共享目录已变化，请重新拖入")
	}
	win := mygo.CallerWindow(ctx)
	return ftp.ImportFile(ctx, directory, source, policy, func(progress ftp.ImportProgress) {
		if win != nil {
			_ = ftpImportProgress.Emit(win, progress)
		}
	})
}

func (b *WeTermBridge) FTPPassword() string { return b.ftp.Password() }
func (b *WeTermBridge) StopFTP()            { b.ftp.Stop() }

type ftpSettingsFile struct {
	ftp.Config
	User              string `json:"user"`
	ProtectedPassword []byte `json:"protectedPassword,omitempty"`
	AutoStart         bool   `json:"autoStart"`
}

func (b *WeTermBridge) ftpSettingsPath() (string, error) {
	path, err := b.workspacePath()
	if err != nil || path == "" {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), "ftp.json"), nil
}

func (b *WeTermBridge) FTPSettings() (ftp.Preferences, error) {
	return b.readFTPSettings(false)
}

func (b *WeTermBridge) readFTPSettings(startup bool) (ftp.Preferences, error) {
	c := ftp.Preferences{Config: ftp.Config{Port: 21}}
	path, err := b.ftpSettingsPath()
	if err != nil || path == "" {
		return c, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var saved ftpSettingsFile
	if err := json.Unmarshal(data, &saved); err != nil {
		return c, errors.New("FTP 设置文件无效")
	}
	if startup && !saved.AutoStart {
		return c, nil
	}
	c.Config, c.User, c.AutoStart = saved.Config, saved.User, saved.AutoStart
	if len(saved.ProtectedPassword) > 0 {
		plain, err := protectCredential(saved.ProtectedPassword, false)
		if err != nil {
			return ftp.Preferences{}, errors.New("无法读取保存的 FTP 密码，请重新设置")
		}
		c.Password = string(plain)
		clear(plain)
	}
	return c, c.Validate()
}

// Only start on the explicitly saved interface. Never fall back to another VPN.
func (b *WeTermBridge) restoreFTP() error {
	if b.testWindow || b.smoke {
		return nil
	}
	c, err := b.readFTPSettings(true)
	if err != nil || !c.AutoStart {
		return err
	}
	return b.StartFTP(c)
}

func (b *WeTermBridge) FTPStartupError() string { return b.ftpStartupError }

func (b *WeTermBridge) SaveFTPSettings(c ftp.Preferences) error {
	if c.AutoStart && (c.IP == "" || c.Directory == "") {
		return errors.New("自动启动需要指定监听网卡和共享目录")
	}
	if err := c.Validate(); err != nil {
		return err
	}
	path, err := b.ftpSettingsPath()
	if err != nil || path == "" {
		return err
	}
	saved := ftpSettingsFile{Config: c.Config, User: c.User, AutoStart: c.AutoStart}
	if c.Password != "" {
		saved.ProtectedPassword, err = protectCredential([]byte(c.Password), true)
		if err != nil {
			return fmt.Errorf("无法加密 FTP 密码：%w", err)
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	// Publish directory and credentials together; never pair a new user with an old password.
	f, err := os.CreateTemp(dir, ".ftp-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(saved); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (b *WeTermBridge) StartFTP(c ftp.Preferences) error {
	if b.smoke && b.smokeDir != "" && c.Directory == b.smokeDir && c.IP == "127.0.0.1" {
		c.ReadOnly = true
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
	if b.testWindow || b.smoke {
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
