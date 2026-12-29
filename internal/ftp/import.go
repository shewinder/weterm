package ftp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"
)

// A local import does not need a running server. Never hold a service or
// transfer lock during copying, even when another client is downloading.
func openDirectory(dir string) (*os.Root, error) {
	if !validDirectory(dir) {
		return nil, errors.New("请选择本地专用共享目录，不能共享整个磁盘")
	}
	return os.OpenRoot(filepath.Clean(dir))
}

func DirectoryFiles(dir string) ([]File, error) {
	root, err := openDirectory(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return sharedFiles(root)
}

type ImportProgress struct {
	Bytes int64 `json:"bytes"`
	Total int64 `json:"total"`
}

// ImportFile returns "exists" before copying a conflict so the desktop can
// ask for a decision. "skip" applies only to conflicts, not to new files.
func ImportFile(ctx context.Context, dir, source, policy string, report func(ImportProgress)) (string, error) {
	name := filepath.Base(source)
	if !filepath.IsAbs(source) || !allowed(name) {
		return "", errors.New("文件名不适用于 FTP 共享")
	}
	info, err := os.Lstat(source)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("仅支持普通文件，不支持文件夹或链接")
	}
	root, err := openDirectory(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	target, err := root.Lstat(name)
	switch {
	case errors.Is(err, os.ErrNotExist):
		target = nil
	case err != nil:
		return "", err
	case !target.Mode().IsRegular():
		return "", errors.New("目标不是普通文件")
	case os.SameFile(info, target), policy == "skip":
		return "skipped", nil
	case policy != "replace":
		return "exists", nil
	}
	in, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer in.Close()
	temp := ".weterm-" + credential(12) + ".part"
	out, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	defer root.Remove(temp)
	err = copyContents(ctx, out, in, info.Size(), report)
	closeErr := out.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if target != nil {
		err = root.Rename(temp, name)
	} else {
		// A device may have uploaded this name while the copy was running.
		// Publish without clobbering a file the user did not agree to replace.
		err = root.Link(temp, name)
		if errors.Is(err, os.ErrExist) {
			if policy == "skip" {
				return "skipped", nil
			}
			return "exists", nil
		}
	}
	if err != nil {
		return "", err
	}
	return "copied", nil
}

func copyContents(ctx context.Context, dst io.Writer, src io.Reader, total int64, report func(ImportProgress)) error {
	buf := make([]byte, 256<<10)
	var last time.Time
	var copied int64
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, err := src.Read(buf)
		if n > 0 {
			written, writeErr := dst.Write(buf[:n])
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
			copied += int64(n)
			if report != nil && (copied == total || time.Since(last) >= 100*time.Millisecond) {
				report(ImportProgress{Bytes: copied, Total: total})
				last = time.Now()
			}
		}
		if err == io.EOF {
			if copied != total {
				return errors.New("复制期间源文件大小发生变化")
			}
			return nil
		}
		if err != nil {
			return err
		}
	}
}
