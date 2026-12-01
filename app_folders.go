//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	pcModel "usb-sync/pcStorage"
	usbvault "usb-sync/usbVault"
)

func (a *App) IsFolderLocked() bool {
	if a.folderStore == nil {
		return false
	}
	return a.folderStore.IsLocked()
}

func (a *App) LockInitialFolder(dirPath string) (string, error) {
	if a.folderStore == nil {
		return "", errors.New("folderStore не инициализирован")
	}
	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	folderID, err := a.folderStore.LockInitialFolder(baseCtx, dirPath)
	if err != nil {
		return "", err
	}

	if usbRoot, ok := findRemovableDriveRoot(); ok {
		vaultPath := filepath.Join(usbRoot, usbvault.VaultFileName)
		if pc := a.getCurrentPC(); pc != nil {
			if rec, idx, findErr := usbvault.FindPCByHWID(vaultPath, pc.RawFingerprint); findErr == nil && rec != nil {
				_ = usbvault.UpdatePCFolderPath(vaultPath, idx, a.folderStore.LastPath())
			}
		}
	}

	return folderID, nil
}

func (a *App) getCurrentPC() *pcModel.PCInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.currentPC
}

func (a *App) ensureCurrentPC() (*pcModel.PCInfo, error) {
	if pc := a.getCurrentPC(); pc != nil {
		return pc, nil
	}
	collected, err := pcModel.CollectPCInfo()
	if err != nil {
		return nil, fmt.Errorf("не удалось определить HWID ПК: %w", err)
	}
	a.mu.Lock()
	a.currentPC = collected
	a.mu.Unlock()
	return collected, nil
}

func (a *App) currentTrackedFolderPath() string {
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return ""
	}
	return a.folderStore.LastPath()
}
