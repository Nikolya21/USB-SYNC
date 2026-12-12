//go:build windows || integration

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
	if a.probe == nil || a.probe() != state.volume {
		return usbvault.Header{}, ErrUSBDisconnected
	}
	header, records, err := usbvault.LoadAllRecords(filepath.Join(usbRoot, usbvault.VaultFileName))
	if err != nil {
		return usbvault.Header{}, err
	}
	if header.Salt != state.vaultSalt {
		return usbvault.Header{}, ErrPCNotAuthorized
	}
	pc := a.getCurrentPC()
	if pc != nil {
		for _, record := range records {
			if record.HWID == pc.RawFingerprint {
				return header, nil
			}
		}
	}
	return usbvault.Header{}, ErrPCNotAuthorized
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
	if err := checkVaultBinding(basePath); err != nil {
		return syncPaths{}, err
	}
	return syncPaths{usbRoot, localDir, usbDir, basePath}, nil
}

func (p syncPaths) destinations() syncengine.Paths {
	return syncengine.Paths{Local: p.localDir, USB: p.usbDir, Base: p.basePath}
}

type preparedSession struct {
	id    string
	paths syncPaths
	sync  *syncengine.PreparedSync
}

type SyncPreview struct {
	Directories    []string                `json:"directories,omitempty"`
	Bytes          int64                   `json:"bytes"`
	Deletes        int                     `json:"deletes"`
	Publish        bool                    `json:"publish"`
	FirstDownload  bool                    `json:"first_download"`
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
	if err := paths.destinations().Check(); err != nil {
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
	var summary syncengine.Summary
	if len(prepared.Plan.Conflicts) == 0 {
		summary, err = syncengine.Inspect(ctx, paths.destinations(), prepared)
		if err != nil {
			return SyncPreview{}, err
		}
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
	if summary.UpdateBase {
		preview.Plan.Operations = summary.Operations
		for _, op := range summary.Operations {
			if prepared.Target[op.Path].Directory || prepared.Base.Entries[op.Path].Directory {
				preview.Directories = append(preview.Directories, op.Path)
			}
		}
		preview.Bytes, preview.Deletes, preview.Publish = summary.Bytes, summary.Deletes, summary.Publish
		preview.FirstDownload = prepared.Base.Revision == 0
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
func (a *App) ApplySync(planID string, confirmDeletes bool) (syncengine.Result, error) {
	if planID == "" {
		return syncengine.Result{}, syncengine.ErrStalePlan
	}
	ctx, finish, session, err := a.startUSBTask(planID)
	if err != nil {
		return syncengine.Result{}, err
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
	return syncengine.Apply(ctx, paths.destinations(), session.sync, confirmDeletes, checkBinding)
}

func (a *App) DiscardSync(planID string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prepared != nil && a.prepared.id == planID {
		a.prepared = nil
	}
}

func (a *App) RecoverSync() error {
	ctx, finish, err := a.beginUSBTask()
	if err != nil {
		return err
	}
	defer finish()
	paths, err := a.linkedSyncPaths(ctx)
	if err != nil {
		return err
	}
	return syncengine.Recover(ctx, paths.destinations(), func() error {
		current, err := a.linkedSyncPaths(ctx)
		if err != nil {
			return err
		}
		if current != paths {
			return syncengine.ErrStalePlan
		}
		return nil
	})
}
