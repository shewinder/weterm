package ftp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"

	server "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func allowed(name string) bool {
	return filepath.IsLocal(name) && !strings.HasPrefix(name, ".") &&
		!strings.HasSuffix(name, ".") && name == strings.TrimSpace(name) &&
		!strings.ContainsAny(name, "/\\:") && strings.IndexFunc(name, unicode.IsControl) < 0
}
func list(root *os.Root) ([]os.FileInfo, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	files := make([]os.FileInfo, 0, len(entries))
	for _, e := range entries {
		if !allowed(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err == nil && info.Mode().IsRegular() {
			files = append(files, info)
		}
	}
	return files, nil
}
func (s *Service) Files() ([]File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []File{}
	if s.current == nil || !s.current.active() {
		return out, nil
	}
	infos, err := list(s.current.root)
	if err != nil {
		return nil, err
	}
	for _, i := range infos {
		out = append(out, File{i.Name(), i.Size()})
	}
	return out, nil
}

type clientFS struct {
	afero.Fs
	d      *driver
	remote string
}

func (f *clientFS) Stat(path string) (os.FileInfo, error) {
	if path == "/" || path == "." || path == "" {
		return f.d.root.Stat(".")
	}
	name := strings.TrimPrefix(path, "/")
	if !allowed(name) {
		return nil, os.ErrPermission
	}
	info, err := f.d.root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrPermission
	}
	return info, nil
}
func (f *clientFS) ReadDir(path string) ([]os.FileInfo, error) {
	if path != "/" && path != "." && path != "" {
		return nil, os.ErrPermission
	}
	return list(f.d.root)
}
func (f *clientFS) GetHandle(path string, flags int, offset int64) (server.FileTransfer, error) {
	name := strings.TrimPrefix(path, "/")
	if !allowed(name) {
		return nil, os.ErrPermission
	}
	d := f.d
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.status.Running {
		return nil, os.ErrClosed
	}
	tr := &transfer{d: d, name: name, started: time.Now()}
	task := Task{Name: name, Remote: f.remote, Direction: "发送到设备", State: "传输中"}
	var err error
	if flags == os.O_RDONLY {
		info, e := f.Stat(path)
		if e != nil {
			return nil, e
		}
		if offset < 0 || offset > info.Size() {
			return nil, os.ErrInvalid
		}
		task.Total = info.Size() - offset
		tr.file, err = d.root.Open(name)
	} else {
		if !d.status.Config.Upload || flags&os.O_APPEND != 0 || offset != 0 {
			return nil, os.ErrPermission
		}
		if _, e := d.root.Lstat(name); !errors.Is(e, os.ErrNotExist) {
			return nil, os.ErrExist
		}
		task.Direction = "取回到电脑"
		task.Total = -1
		tr.temp = ".weterm-" + credential(12) + ".part"
		tr.file, err = d.root.OpenFile(tr.temp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	}
	if err != nil {
		return nil, err
	}
	d.transfers.Add(1)
	d.next++
	tr.id = d.next
	task.ID = tr.id
	if len(d.status.Tasks) >= 100 {
		i := slices.IndexFunc(d.status.Tasks, func(t Task) bool { return t.State != "传输中" })
		if i >= 0 {
			d.status.Tasks = slices.Delete(d.status.Tasks, i, i+1)
		}
	}
	d.status.Tasks = append(d.status.Tasks, task)
	return tr, nil
}

// Do not embed *os.File: io.Copy would bypass the counters via ReaderFrom or WriterTo.
type transfer struct {
	d          *driver
	file       *os.File
	name, temp string
	id         int
	started    time.Time
	failed     atomic.Bool
}

func (t *transfer) Seek(n int64, whence int) (int64, error) { return t.file.Seek(n, whence) }
func (t *transfer) TransferError(error)                     { t.failed.Store(true) }
func (t *transfer) Read(p []byte) (int, error) {
	n, e := t.file.Read(p)
	t.update(n, false)
	return n, e
}
func (t *transfer) Write(p []byte) (int, error) {
	n, e := t.file.Write(p)
	t.update(n, false)
	return n, e
}
func (t *transfer) update(n int, done bool) {
	d := t.d
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := len(d.status.Tasks) - 1; i >= 0; i-- {
		v := &d.status.Tasks[i]
		if v.ID != t.id {
			continue
		}
		v.Bytes += int64(n)
		v.Speed = int64(float64(v.Bytes) / max(time.Since(t.started).Seconds(), 0.001))
		if done {
			v.State = "完成"
			if t.failed.Load() {
				v.State = "失败"
			}
			d.logLocked(v.Remote + " · " + v.Direction + " · " + v.Name + " · " + v.State)
		}
		return
	}
}
func (t *transfer) Close() error {
	defer t.d.transfers.Done()
	err := t.file.Close()
	d := t.d
	d.mu.Lock()
	if !d.status.Running {
		err = os.ErrClosed
	}
	if t.temp != "" {
		// A hard link publishes a complete upload atomically without replacing an
		// existing file, even when two clients finish the same name concurrently.
		if err == nil && !t.failed.Load() {
			err = d.root.Link(t.temp, t.name)
			if err == nil {
				d.status.Uploads++
			}
		}
		_ = d.root.Remove(t.temp)
	}
	d.mu.Unlock()
	if err != nil {
		t.failed.Store(true)
	}
	t.update(0, true)
	return err
}

var _ server.ClientDriverExtentionFileTransfer = (*clientFS)(nil)
var _ server.ClientDriverExtensionFileList = (*clientFS)(nil)
var _ server.FileTransferError = (*transfer)(nil)
