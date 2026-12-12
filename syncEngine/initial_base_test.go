package syncEngine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"usb-sync/folders"
)

func TestInitialBaseTwoPCs(t *testing.T) {
	first, second, usb := t.TempDir(), t.TempDir(), t.TempDir()
	path := "docs/план.txt"
	ctx := t.Context()
	writeTestFile(t, filepath.Join(first, path), "v1", time.Time{})
	writeTestFile(t, filepath.Join(second, path), "v1", time.Time{})
	localBase := filepath.Join(t.TempDir(), "base_manifest.bin")
	otherBase := filepath.Join(t.TempDir(), "base_manifest.bin")
	remotePath := filepath.Join(usb, ManifestFileName)
	if err := InitializeBaseManifest(ctx, first, usb, localBase); err != nil {
		t.Fatal(err)
	}
	remote, err := readManifest(remotePath)
	if err != nil || !remote.MetadataOnly || remote.Revision != 1 || len(remote.Entries) != 2 || !remote.Entries["docs"].Directory {
		t.Fatalf("первичная публикация: %+v, %v", remote, err)
	}
	if files, err := os.ReadDir(usb); err != nil || len(files) != 1 {
		t.Fatalf("на USB должен быть только манифест: %v, %v", files, err)
	}
	if err := InitializeBaseManifest(ctx, second, usb, otherBase); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(second, path), "v2", time.Time{})
	if err := InitializeBaseManifest(ctx, second, usb, otherBase); err != nil {
		t.Fatal(err)
	}
	base, err := LoadBaseManifest(otherBase)
	if err != nil || base.Revision != 1 || base.Entries[path].ContentHash != remote.Entries[path].ContentHash {
		t.Fatalf("повторная привязка изменила историю: %+v, %v", base, err)
	}

	cache := filepath.Join(t.TempDir(), "local_cache.bin")
	if _, err := SyncFoldersWithBase(ctx, usb, first, cache, remotePath, localBase, false); !errors.Is(err, ErrMetadataOnly) {
		t.Fatalf("получение без полной копии: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(first, path)); err != nil || string(data) != "v1" {
		t.Fatalf("файл потерян: %s, %v", data, err)
	}
	if old, err := LoadBaseManifest(localBase); err != nil || old.Revision != 1 {
		t.Fatalf("неудачное получение изменило снимок: %+v, %v", old, err)
	}
	if _, err := SyncFoldersWithBase(ctx, first, usb, cache, remotePath, localBase, true); err != nil {
		t.Fatal(err)
	}
	if saved, err := LoadBaseManifest(localBase); err != nil || saved.Revision != 2 {
		t.Fatalf("после отправки снимок не обновился: %+v, %v", saved, err)
	}
	if _, err := SyncFoldersWithBase(ctx, usb, first, cache, remotePath, localBase, false); err != nil {
		t.Fatalf("после полной записи получение должно работать: %v", err)
	}
	if saved, err := LoadBaseManifest(localBase); err != nil || saved.Revision != 3 {
		t.Fatalf("после получения снимок не обновился: %+v, %v", saved, err)
	}
}

func TestInitialMismatchAllowsReselect(t *testing.T) {
	root, usb := t.TempDir(), t.TempDir()
	ctx := t.Context()
	store, err := folders.NewTrackedFolderStore([]byte("test-secret"), filepath.Join(root, "lock.json"), FolderMarkerName)
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(usb, "data", "existing"), "usb", time.Time{})
	local := t.TempDir()
	link := func() error {
		_, err := store.LockInitialFolderWithSetup(ctx, local, usb, "data", func(id string) error {
			return InitializeBaseManifest(ctx, local, filepath.Join(usb, "data"), filepath.Join(root, id, "base_manifest.bin"))
		})
		return err
	}
	if err := link(); !errors.Is(err, ErrInitialMismatch) || store.IsLocked() {
		t.Fatalf("несовпадающая папка закреплена: %v", err)
	}
	if _, err := os.Stat(filepath.Join(local, FolderMarkerName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("после ошибки остался маркер: %v", err)
	}
	writeTestFile(t, filepath.Join(local, "existing"), "usb", time.Time{})
	if err := link(); err != nil || !store.IsLocked() {
		t.Fatalf("повторный выбор не удался: %v", err)
	}
}

func TestInitialBaseExistingUSB(t *testing.T) {
	ctx := t.Context()
	root := t.TempDir()
	local, usb := filepath.Join(root, "pc"), filepath.Join(root, "usb")
	basePath := filepath.Join(root, "cfg", "base_manifest.bin")
	path := "docs/отчёт.txt"
	writeTestFile(t, filepath.Join(usb, path), "v1", time.Unix(100, 0))
	writeTestFile(t, filepath.Join(local, path), "v2", time.Unix(200, 0))
	entries, err := ScanDirectory(ctx, usb, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	remote := &Manifest{Revision: 7, Entries: entries}
	if err := SaveManifest(filepath.Join(usb, ManifestFileName), remote); err != nil {
		t.Fatal(err)
	}

	// Равный размер при разных хешах не означает согласованное состояние.
	if err := InitializeBaseManifest(ctx, local, usb, basePath); !errors.Is(err, ErrInitialMismatch) {
		t.Fatalf("ожидалось расхождение, получено %v", err)
	}
	if _, err := LoadBaseManifest(basePath); !errors.Is(err, ErrBaseManifestNotFound) {
		t.Fatalf("при расхождении появилась история: %v", err)
	}
	writeTestFile(t, filepath.Join(local, path), "v1", time.Unix(200, 0))
	writeTestFile(t, filepath.Join(local, FolderMarkerName), "marker", time.Time{})
	if err := InitializeBaseManifest(ctx, local, usb, basePath); err != nil {
		t.Fatal(err)
	}
	base, err := LoadBaseManifest(basePath)
	if err != nil || base.Revision != 7 || len(base.Entries) != 2 || !base.Entries["docs"].Directory ||
		base.Entries[path].ContentHash != entries[path].ContentHash {
		t.Fatalf("неверная начальная база: %+v, %v", base, err)
	}
}

func TestInitialBaseAborted(t *testing.T) {
	root := t.TempDir()
	local, usb := t.TempDir(), t.TempDir()
	basePath := filepath.Join(root, "base_manifest.bin")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := InitializeBaseManifest(ctx, local, usb, basePath); !errors.Is(err, context.Canceled) {
		t.Fatalf("отмена: %v", err)
	}
	writeTestFile(t, filepath.Join(usb, ManifestFileName), "broken", time.Time{})
	if err := InitializeBaseManifest(t.Context(), local, usb, basePath); !errors.Is(err, ErrInvalidManifest) {
		t.Fatalf("повреждённый USB-манифест: %v", err)
	}
	if _, err := os.Stat(basePath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("после ошибки появилась история: %v", err)
	}
}
