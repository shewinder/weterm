package main

import (
	"embed"
	"errors"
	"os"
)

//go:embed scripts/windershell.d.ts scripts/jsconfig.json
var quickTypes embed.FS

// Seed editor support on explicit directory open, never on script execution.
// Existing files belong to the user and must not be overwritten.
func installQuickTypes(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if linkedScript(info) {
		return errors.New("脚本目录不能是链接")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for _, name := range []string{"windershell.d.ts", "jsconfig.json"} {
		data, err := quickTypes.ReadFile("scripts/" + name)
		if err != nil {
			return err
		}
		file, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, writeErr := file.Write(data)
		closeErr := file.Close()
		if err := errors.Join(writeErr, closeErr); err != nil {
			_ = root.Remove(name)
			return err
		}
	}
	return nil
}
