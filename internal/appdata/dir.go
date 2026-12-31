// Package appdata keeps all persistent desktop state in the same directory.
package appdata

import (
	"errors"
	"os"
	"path/filepath"
)

func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return resolve(base)
}

// Use an existing workspace in place instead of moving credentials and logs.
func resolve(base string) (string, error) {
	current := filepath.Join(base, "WinderShell")
	for _, dir := range []string{current, filepath.Join(base, "WeTerm")} {
		info, err := os.Stat(dir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return dir, nil
		}
	}
	return current, nil
}
