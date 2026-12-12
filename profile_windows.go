//go:build windows

package main

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

func profileKey(data []byte, protect bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 65536 {
		return nil, errors.New("некорректный ключ профиля")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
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
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}

// Keep support for existing marker secrets. New installations can start by
// double-clicking the executable. Only the local marker key is DPAPI protected.
func loadProfileSecret(dir string) ([]byte, error) {
	path := filepath.Join(dir, "marker.key")
	if b, err := os.ReadFile(path); err == nil {
		return profileKey(b, false)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	if embeddedRootSecret != "" {
		return []byte(embeddedRootSecret), nil
	}
	if original := os.Getenv("ROOTSECRET"); original != "" {
		return []byte(original), nil
	}
	if _, err := os.Lstat(filepath.Join(dir, "folder_lock.json")); err == nil {
		return nil, errors.New("найдена старая привязка. Задайте прежний ROOTSECRET или восстановите файл marker.key этого профиля")
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	encrypted, err := profileKey(secret, true)
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(encrypted); err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	return secret, nil
}

func startupFailure(err error) {
	title, _ := windows.UTF16PtrFromString("USB-SYNC")
	msg, _ := windows.UTF16PtrFromString("Не удалось запустить приложение.\n" + err.Error())
	_, _ = windows.MessageBox(0, msg, title, windows.MB_OK|windows.MB_ICONERROR)
}
