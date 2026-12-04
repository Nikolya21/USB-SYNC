package folders

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestTrackedFolderLifecycleAndTamperDetection(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()

	cfgPath := filepath.Join(base, "cfg", "folder_lock.json")
	trackedDir := filepath.Join(base, "MyDocs")
	usbRoot := filepath.Join(base, "USB_E")
	_ = os.MkdirAll(trackedDir, 0o700)
	_ = os.MkdirAll(usbRoot, 0o700)

	secret := []byte("super-secret-root-key-32-bytes!!")
	store, err := NewTrackedFolderStore(secret, cfgPath, ".usb_sync_folder.json")
	if err != nil {
		t.Fatalf("NewTrackedFolderStore: %v", err)
	}
	if store.IsLocked() {
		t.Fatal("новая папка не должна быть заблокирована до LockInitialFolder")
	}

	folderID, err := store.LockInitialFolder(ctx, trackedDir, usbRoot, ".usb_sync_data")
	if err != nil || folderID == "" {
		t.Fatalf("LockInitialFolder: id=%q err=%v", folderID, err)
	}

	// Повторная привязка должна блокироваться
	if _, err := store.LockInitialFolder(ctx, trackedDir, usbRoot, ".usb_sync_data"); err != ErrAlreadyLocked {
		t.Fatalf("ожидалась ErrAlreadyLocked, получено: %v", err)
	}

	// Проверка разрешения пути на другой букве флешки (например F:\)
	usbPath, err := store.ResolveUSBFolderPath(`F:\`)
	if err != nil || usbPath != filepath.Join(`F:\`, ".usb_sync_data") {
		t.Fatalf("ResolveUSBFolderPath: path=%q err=%v", usbPath, err)
	}

	// Перезагрузка store из конфига на диске
	reloaded, err := NewTrackedFolderStore(secret, cfgPath, ".usb_sync_folder.json")
	if err != nil || !reloaded.IsLocked() || reloaded.FolderID() != folderID {
		t.Fatalf("не восстановилось состояние из конфига: err=%v", err)
	}

	// Перемещение локальной папки пользователем -> VerifyFolder должен обновить LastPath
	movedDir := filepath.Join(base, "MovedDocs")
	if err := os.Rename(trackedDir, movedDir); err != nil {
		t.Fatal(err)
	}
	if err := reloaded.VerifyFolder(ctx, movedDir); err != nil {
		t.Fatalf("VerifyFolder после перемещения: %v", err)
	}
	if reloaded.LastPath() != movedDir {
		t.Fatalf("LastPath не обновился: %q", reloaded.LastPath())
	}

	// Попытка подделать маркер -> ошибка ErrMarkerInvalid
	markerFile := filepath.Join(movedDir, ".usb_sync_folder.json")
	_ = os.WriteFile(markerFile, []byte(`{"version":1,"data":"AAAA","sig":"0000"}`), 0o600)
	if err := reloaded.VerifyFolder(ctx, movedDir); err == nil {
		t.Fatal("ожидалась ошибка при повреждённом маркере")
	}
}
