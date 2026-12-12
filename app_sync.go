//go:build windows

package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	syncengine "usb-sync/syncEngine"
	usbvault "usb-sync/usbVault"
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
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return syncengine.SyncStats{}, ErrFolderNotLinked
	}
	ctx, finish, err := a.beginUSBTask()
	if err != nil {
		return syncengine.SyncStats{}, err
	}
	defer finish()
	fmt.Printf("Старт операции: %s\n", name)
	return work(ctx)
}

func (a *App) beginUSBTask() (context.Context, func(), error) {
	if !a.usbConnected.Load() {
		return nil, nil, ErrUSBDisconnected
	}

	a.mu.Lock()
	if !a.authState.Authorized {
		a.mu.Unlock()
		return nil, nil, ErrPCNotAuthorized
	}
	if a.busy {
		a.mu.Unlock()
		return nil, nil, ErrOperationBusy
	}
	taskCtx, cancel := context.WithCancel(a.ctx)
	a.busy = true
	a.cancelTask = cancel
	a.mu.Unlock()

	finish := func() {
		cancel()
		a.mu.Lock()
		a.busy = false
		a.cancelTask = nil
		a.mu.Unlock()
	}

	if !a.usbConnected.Load() {
		finish()
		return nil, nil, ErrUSBDisconnected
	}
	return taskCtx, finish, nil
}

func (a *App) authorizedVault(usbRoot string) (usbvault.Header, error) {
	state := a.GetUSBAuthState()
	if usbRoot == "" || state.DriveRoot != usbRoot || !state.Authorized {
		return usbvault.Header{}, ErrPCNotAuthorized
	}
	header, err := usbvault.ReadHeader(filepath.Join(usbRoot, usbvault.VaultFileName))
	if err != nil {
		return usbvault.Header{}, err
	}
	if header.Salt != state.vaultSalt {
		return usbvault.Header{}, ErrPCNotAuthorized
	}
	return header, nil
}

func (a *App) syncLinkedFolder(ctx context.Context, push bool) (syncengine.SyncStats, error) {
	var empty syncengine.SyncStats
	usbRoot := a.GetUSBAuthState().DriveRoot
	localDir := a.folderStore.LastPath()
	if err := a.folderStore.VerifyFolder(ctx, localDir); err != nil {
		return empty, err
	}
	usbDir, err := a.folderStore.ResolveUSBFolderPath(usbRoot)
	if err != nil {
		return empty, err
	}
	header, err := a.authorizedVault(usbRoot)
	if err != nil {
		return empty, err
	}
	basePath, err := baseManifestPath(header, a.folderStore.FolderID())
	if err != nil {
		return empty, err
	}
	cachePath := filepath.Join(filepath.Dir(basePath), "local_cache.bin")
	manifestPath := filepath.Join(usbDir, syncengine.ManifestFileName)
	src, dst := localDir, usbDir
	if !push {
		src, dst = usbDir, localDir
	}
	return syncengine.SyncFoldersWithBase(ctx, src, dst, cachePath, manifestPath, basePath, push)
}

// PushData — кнопка «Влить данные» (ПК -> Флешка)
func (a *App) PushData() (syncengine.SyncStats, error) {
	return a.runGuardedOperation("Влить данные", func(ctx context.Context) (syncengine.SyncStats, error) {
		return a.syncLinkedFolder(ctx, true)
	})
}

// PullData — кнопка «Получить» (Флешка -> ПК)
func (a *App) PullData() (syncengine.SyncStats, error) {
	return a.runGuardedOperation("Получить", func(ctx context.Context) (syncengine.SyncStats, error) {
		return a.syncLinkedFolder(ctx, false)
	})
}
