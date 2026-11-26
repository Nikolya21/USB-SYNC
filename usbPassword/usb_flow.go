package usbpassword

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	VaultFileName         = ".vault.bin"
	initPasswordFileName  = "password_init.txt"
	checkPasswordFileName = "password_check.txt"
)

func ProcessUSBVault(detectUSB bool, usbDrivePath string, workDir string) (*VaultPayload, error) {
	if !detectUSB {
		return nil, ErrUSBNotConnected
	}
	if strings.TrimSpace(usbDrivePath) == "" {
		return nil, errors.New("usb drive path is empty")
	}

	vaultPath := filepath.Join(usbDrivePath, VaultFileName)

	_, statErr := os.Stat(vaultPath)
	vaultExists := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
		return nil, fmt.Errorf("failed to stat vault file: %w", statErr)
	}

	// 1a. Файла контейнера нет -> создаём 1-й файл с паролем, читаем его и создаём контейнер
	if !vaultExists {
		initPassFile := filepath.Join(workDir, initPasswordFileName)
		if err := os.WriteFile(initPassFile, []byte("MySuperSecretUsbPassword123!\n"), 0o600); err != nil {
			return nil, fmt.Errorf("failed to create init password file: %w", err)
		}

		rawPass, err := os.ReadFile(initPassFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read init password file: %w", err)
		}
		password := strings.TrimSpace(string(rawPass))

		blob, err := CreateVault(password, VaultPayload{Initialized: true})
		if err != nil {
			return nil, fmt.Errorf("failed to create vault: %w", err)
		}

		if err := WriteFileAtomic(vaultPath, blob, 0o600); err != nil {
			return nil, fmt.Errorf("failed to write vault to usb: %w", err)
		}

		return &VaultPayload{Initialized: true}, nil
	}

	// 1b. Файл контейнера уже есть -> создаём 2-й файл с паролем, читаем его и проверяем
	checkPassFile := filepath.Join(workDir, checkPasswordFileName)
	if err := os.WriteFile(checkPassFile, []byte("MySuperSecretUsbPassword123!\n"), 0o600); err != nil {
		return nil, fmt.Errorf("failed to create check password file: %w", err)
	}

	rawPass, err := os.ReadFile(checkPassFile)
	if err != nil {
		return nil, fmt.Errorf("failed to read check password file: %w", err)
	}
	password := strings.TrimSpace(string(rawPass))

	blob, err := os.ReadFile(vaultPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read vault from usb: %w", err)
	}

	payload, err := UnlockVault(blob, password)
	if err != nil {
		return nil, err
	}

	return payload, nil
}

func WriteFileAtomic(targetPath string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(targetPath)
	tmpFile, err := os.CreateTemp(dir, ".vault-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()

	cleanup := func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
	}

	if _, err := tmpFile.Write(data); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Chmod(perm); err != nil {
		cleanup()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}
