//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	pcModel "usb-sync/pcStorage"
	usbvault "usb-sync/usbVault"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const defaultUSBDataDir = ".usb_sync_data"

type FolderLinkInfo struct {
	Locked        bool   `json:"locked"`
	LocalPath     string `json:"local_path,omitempty"`
	USBFolderPath string `json:"usb_folder_path,omitempty"`
}

func (a *App) GetFolderLinkInfo() FolderLinkInfo {
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return FolderLinkInfo{Locked: false}
	}

	info := FolderLinkInfo{
		Locked:    true,
		LocalPath: a.folderStore.LastPath(),
	}
	if usbRoot, ok := findRemovableDriveRoot(); ok {
		if usbPath, err := a.folderStore.ResolveUSBFolderPath(usbRoot); err == nil {
			info.USBFolderPath = usbPath
		}
	}
	return info
}

// SelectAndLockFolder открывает диалог выбора папки на ПК, фиксирует её маркером
// и привязывает к папке данных на подключённой флешке.
func (a *App) SelectAndLockFolder() (FolderLinkInfo, error) {
	if a.folderStore == nil {
		return FolderLinkInfo{}, errors.New("folderStore не инициализирован")
	}
	if a.folderStore.IsLocked() {
		return a.GetFolderLinkInfo(), nil
	}

	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return FolderLinkInfo{}, ErrUSBDisconnected
	}

	selectedDir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "Выберите папку на ПК для отслеживания и синхронизации с флешкой",
	})
	if err != nil {
		return FolderLinkInfo{}, err
	}
	if selectedDir == "" {
		return FolderLinkInfo{}, errors.New("выбор папки отменён")
	}

	baseCtx := a.ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}

	if _, err := a.folderStore.LockInitialFolder(baseCtx, selectedDir, usbRoot, defaultUSBDataDir); err != nil {
		return FolderLinkInfo{}, err
	}

	// Записываем выбранный путь в 192-байтовую ячейку текущего ПК на флешке
	vaultPath := filepath.Join(usbRoot, usbvault.VaultFileName)
	if pc := a.getCurrentPC(); pc != nil {
		if rec, idx, findErr := usbvault.FindPCByHWID(vaultPath, pc.RawFingerprint); findErr == nil && rec != nil {
			_ = usbvault.UpdatePCFolderPath(vaultPath, idx, a.folderStore.LastPath())
		}
	}

	a.refreshUSBAuthState(true)
	return a.GetFolderLinkInfo(), nil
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
