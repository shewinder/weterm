package main

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"unsafe"

	"golang.org/x/sys/windows"
	"weterm.local/weterm/internal/appdata"
)

var credentialID = regexp.MustCompile(`^[a-zA-Z0-9-]{1,80}$`)

func credentialPath(id string) (string, error) {
	if !credentialID.MatchString(id) {
		return "", errors.New("invalid credential id")
	}
	dir, err := appdata.Dir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "credentials")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".dpapi"), nil
}

func protectCredential(raw []byte, protect bool) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(raw)), Data: &raw[0]}
	var out windows.DataBlob
	var err error
	if protect {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}

func saveCredential(id, password string) error {
	path, err := credentialPath(id)
	if err != nil {
		return err
	}
	if password == "" {
		if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
			return nil
		} else {
			return err
		}
	}
	encrypted, err := protectCredential([]byte(password), true)
	if err != nil {
		return err
	}
	return os.WriteFile(path, encrypted, 0600)
}

func loadCredential(id string) (string, error) {
	path, err := credentialPath(id)
	if err != nil {
		return "", err
	}
	ciphertext, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	plain, err := protectCredential(ciphertext, false)
	return string(plain), err
}

func deleteCredential(id string) error {
	path, err := credentialPath(id)
	if err != nil {
		return err
	}
	if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else {
		return err
	}
}
