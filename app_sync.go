//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	syncengine "usb-sync/syncEngine"
)

var ErrFolderNotLinked = errors.New("сначала выберите папку на ПК для отслеживания")

func (a *App) abortActiveTask() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancelTask != nil {
		a.cancelTask()
		a.cancelTask = nil
	}
}

func (a *App) runGuardedOperation(name string, work func(ctx context.Context) (syncengine.SyncStats, error)) (syncengine.SyncStats, error) {
	var empty syncengine.SyncStats

	if !a.usbConnected.Load() {
		return empty, ErrUSBDisconnected
	}
	if !a.GetUSBAuthState().Authorized {
		return empty, ErrPCNotAuthorized
	}
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return empty, ErrFolderNotLinked
	}

	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return empty, ErrOperationBusy
	}
	taskCtx, cancel := context.WithCancel(a.ctx)
	a.busy = true
	a.cancelTask = cancel
	a.mu.Unlock()

	defer func() {
		cancel()
		a.mu.Lock()
		a.busy = false
		a.cancelTask = nil
		a.mu.Unlock()
	}()

	if !a.usbConnected.Load() {
		return empty, ErrUSBDisconnected
	}

	fmt.Printf("Старт операции: %s\n", name)
	return work(taskCtx)
}

func (a *App) resolveSyncPaths() (localDir, usbDir, cachePath, usbManifestPath string, err error) {
	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return "", "", "", "", ErrUSBDisconnected
	}

	localDir = a.folderStore.LastPath()
	usbDir, err = a.folderStore.ResolveUSBFolderPath(usbRoot)
	if err != nil {
		return "", "", "", "", err
	}

	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return "", "", "", "", err
	}

	cachePath = filepath.Join(cfgDir, "USB-SYNC", "local_cache.bin")
	usbManifestPath = filepath.Join(usbDir, syncengine.ManifestFileName)
	return localDir, usbDir, cachePath, usbManifestPath, nil
}

// PushData — кнопка «Влить данные» (ПК -> Флешка)
func (a *App) PushData() (syncengine.SyncStats, error) {
	return a.runGuardedOperation("Влить данные", func(ctx context.Context) (syncengine.SyncStats, error) {
		localDir, usbDir, cachePath, usbManifestPath, err := a.resolveSyncPaths()
		if err != nil {
			return syncengine.SyncStats{}, err
		}

		if err := a.folderStore.VerifyFolder(ctx, localDir); err != nil {
			return syncengine.SyncStats{}, err
		}

		return syncengine.SyncFolders(ctx, localDir, usbDir, cachePath, usbManifestPath, true)
	})
}

// PullData — кнопка «Получить» (Флешка -> ПК)
func (a *App) PullData() (syncengine.SyncStats, error) {
	return a.runGuardedOperation("Получить", func(ctx context.Context) (syncengine.SyncStats, error) {
		localDir, usbDir, cachePath, usbManifestPath, err := a.resolveSyncPaths()
		if err != nil {
			return syncengine.SyncStats{}, err
		}

		if err := a.folderStore.VerifyFolder(ctx, localDir); err != nil {
			return syncengine.SyncStats{}, err
		}

		return syncengine.SyncFolders(ctx, usbDir, localDir, cachePath, usbManifestPath, false)
	})
}
