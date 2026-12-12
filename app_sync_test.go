//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"usb-sync/folders"
	syncengine "usb-sync/syncEngine"
	usbvault "usb-sync/usbVault"
)

func TestAppPrepareSync(t *testing.T) {
	if os.Getenv("SYNC_CORE_EXE") == "" {
		t.Skip("set SYNC_CORE_EXE to the built sync-core.exe")
	}
	cfg, local, usb := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("AppData", cfg)
	store, err := folders.NewTrackedFolderStore([]byte("test-secret"), filepath.Join(cfg, "lock.json"), folderMarkerFileName)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.LockInitialFolder(t.Context(), local, usb, defaultUSBDataDir)
	if err != nil {
		t.Fatal(err)
	}
	vault := filepath.Join(usb, usbvault.VaultFileName)
	if err := usbvault.InitTape(vault, "test-password"); err != nil {
		t.Fatal(err)
	}
	header, err := usbvault.ReadHeader(vault)
	if err != nil {
		t.Fatal(err)
	}
	base, err := baseManifestPath(header, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := syncengine.InitializeBaseManifest(t.Context(), local, filepath.Join(usb, defaultUSBDataDir), base); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "new.txt"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}

	app := NewApp(store)
	app.ctx = t.Context()
	app.usbConnected.Store(true)
	if _, err := app.PrepareSync(); !errors.Is(err, ErrPCNotAuthorized) {
		t.Fatalf("ожидался отказ без авторизации, получено %v", err)
	}
	app.authState = USBAuthState{Authorized: true, DriveRoot: usb, vaultSalt: header.Salt}
	preview, err := app.PrepareSync()
	if err != nil {
		t.Fatal(err)
	}
	if preview.PlanID == "" || app.prepared == nil || app.prepared.id != preview.PlanID ||
		!preview.MetadataOnly || len(preview.Plan.Operations) != 1 || preview.Plan.Operations[0].Action != syncengine.Upload {
		t.Fatalf("неверный предпросмотр: %+v", preview)
	}
	if _, err := app.ApplySync(""); !errors.Is(err, syncengine.ErrStalePlan) {
		t.Fatalf("пустой ID: %v", err)
	}
	next, err := app.PrepareSync()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.ApplySync(preview.PlanID); !errors.Is(err, syncengine.ErrStalePlan) {
		t.Fatalf("ID предыдущего плана: %v", err)
	}
	if _, err := app.ApplySync(next.PlanID); !errors.Is(err, syncengine.ErrMetadataOnly) {
		t.Fatalf("нет полной копии: %v", err)
	}
	if _, err := app.ApplySync(next.PlanID); !errors.Is(err, syncengine.ErrStalePlan) {
		t.Fatalf("повторная попытка: %v", err)
	}
	if _, err := app.PushData(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "new.txt"), []byte("edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	next, err = app.PrepareSync()
	if err != nil {
		t.Fatal(err)
	}
	if stats, err := app.ApplySync(next.PlanID); err != nil || stats.Updated != 1 {
		t.Fatalf("применение плана: %+v, %v", stats, err)
	}
	if _, err := app.ApplySync(next.PlanID); !errors.Is(err, syncengine.ErrStalePlan) {
		t.Fatalf("повторное применение: %v", err)
	}
	if err := os.WriteFile(filepath.Join(local, "second.txt"), []byte("second"), 0o600); err != nil {
		t.Fatal(err)
	}
	next, err = app.PrepareSync()
	if err != nil || next.PlanID == "" {
		t.Fatalf("подготовка перед отключением: %v", err)
	}
	app.abortActiveTask()
	if app.prepared != nil {
		t.Fatal("план остался доступен после отключения USB")
	}
}
