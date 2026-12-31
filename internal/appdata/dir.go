// Package appdata keeps all persistent desktop state in the same directory.
package appdata

import (
	"os"
	"path/filepath"
)

func Dir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "WinderShell"), nil
}
