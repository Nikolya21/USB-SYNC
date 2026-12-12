//go:build windows

package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	syncengine "usb-sync/syncEngine"
	usbvault "usb-sync/usbVault"
)

var ErrFolderNotLinked = errors.New("сначала выберите папку на ПК для отслеживания")

func (a *App) abortActiveTask() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.prepared = nil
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
	ctx, finish, _, err := a.startUSBTask("")
	return ctx, finish, err
}

// Проверка ID и изъятие плана выполняются под одной блокировкой с захватом USB.
func (a *App) startUSBTask(planID string) (context.Context, func(), *preparedSession, error) {
	if !a.usbConnected.Load() {
		return nil, nil, nil, ErrUSBDisconnected
	}

	a.mu.Lock()
	if !a.authState.Authorized {
		a.mu.Unlock()
		return nil, nil, nil, ErrPCNotAuthorized
	}
	if a.busy {
		a.mu.Unlock()
		return nil, nil, nil, ErrOperationBusy
	}
	session := a.prepared
	if planID != "" && (session == nil || session.id != planID) {
		a.mu.Unlock()
		return nil, nil, nil, syncengine.ErrStalePlan
	}
	taskCtx, cancel := context.WithCancel(a.ctx)
	a.prepared = nil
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
		return nil, nil, nil, ErrUSBDisconnected
	}
	return taskCtx, finish, session, nil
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

type syncPaths struct {
	usbRoot, localDir, usbDir, basePath string
}

func (a *App) linkedSyncPaths(ctx context.Context) (syncPaths, error) {
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return syncPaths{}, ErrFolderNotLinked
	}
	usbRoot := a.GetUSBAuthState().DriveRoot
	localDir := a.folderStore.LastPath()
	if err := a.folderStore.VerifyFolder(ctx, localDir); err != nil {
		return syncPaths{}, err
	}
	usbDir, err := a.folderStore.ResolveUSBFolderPath(usbRoot)
	if err != nil {
		return syncPaths{}, err
	}
	header, err := a.authorizedVault(usbRoot)
	if err != nil {
		return syncPaths{}, err
	}
	basePath, err := baseManifestPath(header, a.folderStore.FolderID())
	if err != nil {
		return syncPaths{}, err
	}
	return syncPaths{usbRoot, localDir, usbDir, basePath}, nil
}

func (a *App) syncLinkedFolder(ctx context.Context, push bool) (syncengine.SyncStats, error) {
	paths, err := a.linkedSyncPaths(ctx)
	if err != nil {
		return syncengine.SyncStats{}, err
	}
	cachePath := filepath.Join(filepath.Dir(paths.basePath), "local_cache.bin")
	manifestPath := filepath.Join(paths.usbDir, syncengine.ManifestFileName)
	src, dst := paths.localDir, paths.usbDir
	if !push {
		src, dst = dst, src
	}
	return syncengine.SyncFoldersWithBase(ctx, src, dst, cachePath, manifestPath, paths.basePath, push)
}

type preparedSession struct {
	id    string
	paths syncPaths
	sync  *syncengine.PreparedSync
}

type SyncPreview struct {
	PlanID         string                  `json:"plan_id,omitempty"`
	BaseRevision   uint32                  `json:"base_revision"`
	RemoteRevision uint32                  `json:"remote_revision"`
	MetadataOnly   bool                    `json:"metadata_only"`
	Plan           syncengine.ThreeWayPlan `json:"plan"`
}

// PrepareSync возвращает только решения планировщика. Снимки остаются в Go.
func (a *App) PrepareSync() (SyncPreview, error) {
	ctx, finish, err := a.beginUSBTask()
	if err != nil {
		return SyncPreview{}, err
	}
	defer finish()
	paths, err := a.linkedSyncPaths(ctx)
	if err != nil {
		return SyncPreview{}, err
	}
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		appPath, err := os.Executable()
		if err != nil {
			return SyncPreview{}, err
		}
		exe = filepath.Join(filepath.Dir(appPath), "sync-core.exe")
	}
	prepared, err := syncengine.PrepareSync(ctx, paths.localDir, paths.usbDir, paths.basePath, exe)
	if err != nil {
		return SyncPreview{}, err
	}
	// За время сканирования на той же букве диска мог появиться другой USB.
	current, err := a.linkedSyncPaths(ctx)
	if err != nil {
		return SyncPreview{}, err
	}
	if current != paths {
		return SyncPreview{}, errors.New("привязка изменилась во время подготовки плана")
	}
	preview := SyncPreview{
		BaseRevision: prepared.Base.Revision, RemoteRevision: prepared.Remote.Revision,
		MetadataOnly: prepared.Remote.MetadataOnly, Plan: prepared.Plan,
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return SyncPreview{}, err
	}
	if len(prepared.Plan.Operations) > 0 {
		var id [16]byte
		if _, err := rand.Read(id[:]); err != nil {
			return SyncPreview{}, err
		}
		preview.PlanID = fmt.Sprintf("%x", id)
		a.prepared = &preparedSession{id: preview.PlanID, paths: paths, sync: prepared}
	}
	return preview, nil
}

// ApplySync принимает только одноразовый ID. Пути и операции берутся из PrepareSync.
func (a *App) ApplySync(planID string) (syncengine.SyncStats, error) {
	if planID == "" {
		return syncengine.SyncStats{}, syncengine.ErrStalePlan
	}
	ctx, finish, session, err := a.startUSBTask(planID)
	if err != nil {
		return syncengine.SyncStats{}, err
	}
	defer finish()
	paths := session.paths
	checkBinding := func() error {
		current, err := a.linkedSyncPaths(ctx)
		if err != nil {
			return err
		}
		if current != paths {
			return syncengine.ErrStalePlan
		}
		return nil
	}
	cachePath := filepath.Join(filepath.Dir(paths.basePath), "local_cache.bin")
	return session.sync.Apply(ctx, paths.localDir, paths.usbDir, paths.basePath, cachePath, checkBinding)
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
