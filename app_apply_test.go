//go:build windows || integration

package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"usb-sync/folders"
	pc "usb-sync/pcStorage"
	engine "usb-sync/syncEngine"

	vault "usb-sync/usbVault"
)

func TestApplyFromPreview(t *testing.T) {
	if os.Getenv("SYNC_CORE_EXE") == "" {
		t.Skip("set SYNC_CORE_EXE to the built sync-core.exe")
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, local, usb := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("AppData", cfg)
	t.Setenv("XDG_CONFIG_HOME", cfg)
	store, err := folders.NewTrackedFolderStore([]byte("test-secret"), filepath.Join(cfg, "lock.json"), folderMarkerFileName)
	check(err)
	src := filepath.Join(local, "a.txt")
	check(os.WriteFile(src, []byte("A0"), 0600))
	vaultPath := filepath.Join(usb, vault.VaultFileName)
	check(vault.InitializeWithPC(vaultPath, "test-password", vault.PCRecord{HWID: [16]byte{1}}))
	header, err := vault.ReadHeader(vaultPath)
	check(err)
	dir := filepath.Join(usb, defaultUSBDataDir)
	dst := filepath.Join(dir, "a.txt")
	_, err = store.LockInitialFolderWithSetup(t.Context(), local, usb, defaultUSBDataDir, func(id string) error {
		base, err := baseManifestPath(header, id)
		if err != nil {
			return err
		}
		if err := (engine.Paths{Local: local, USB: dir, Base: base}).Check(); err != nil {
			return err
		}
		return engine.InitializeBaseManifest(t.Context(), local, dir, base)
	})
	check(err)
	app := NewApp(store)
	app.ctx = t.Context()
	app.usbConnected.Store(true)
	app.currentPC = &pc.PCInfo{RawFingerprint: [16]byte{1}}
	app.probe = func() medium { return observe(usb, 1) }
	app.poll(true)
	prepare := func() SyncPreview {
		t.Helper()
		p, err := app.PrepareSync()
		check(err)
		return p
	}
	expectFile := func() {
		t.Helper()
		data, err := os.ReadFile(dst)
		check(err)
		if string(data) != "A0" {
			t.Fatalf("unexpected USB contents %q", data)
		}
	}

	initial := prepare()
	if !initial.Publish || !initial.MetadataOnly || initial.Bytes != 2 || initial.PlanID == "" || len(initial.Plan.Operations) != 1 || initial.Plan.Operations[0].Action != engine.Upload {
		t.Fatalf("first copy missing from preview: %+v", initial)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("unexpected data before apply: %v", err)
	}
	app.DiscardSync(initial.PlanID)
	if _, err := app.ApplySync(initial.PlanID, false); !errors.Is(err, engine.ErrStalePlan) {
		t.Fatalf("discarded plan: %v", err)
	}

	next := prepare()
	app.DiscardSync(initial.PlanID)
	if _, err := app.ApplySync("unknown", false); !errors.Is(err, engine.ErrStalePlan) {
		t.Fatalf("unexpected plan ID: %v", err)
	}
	result, err := app.ApplySync(next.PlanID, false)
	check(err)
	if result.Revision != 2 || result.Operations != 1 || result.Warning != "" {
		t.Fatal(result)
	}
	expectFile()
	if _, err := app.ApplySync(next.PlanID, false); !errors.Is(err, engine.ErrStalePlan) {
		t.Fatalf("replayed plan: %v", err)
	}
	if p := prepare(); p.PlanID != "" || p.MetadataOnly || p.BaseRevision != 2 || p.RemoteRevision != 2 {
		t.Fatalf("unexpected change after apply: %+v", p)
	}

	check(os.Remove(src))
	deletion := prepare()
	if deletion.Deletes != 1 || deletion.PlanID == "" {
		t.Fatal(deletion)
	}
	if _, err := app.ApplySync(deletion.PlanID, false); !errors.Is(err, engine.ErrConfirm) {
		t.Fatalf("unconfirmed deletion: %v", err)
	}
	expectFile()
	if _, err := app.ApplySync(deletion.PlanID, true); !errors.Is(err, engine.ErrStalePlan) {
		t.Fatalf("reused failed plan: %v", err)
	}
	_, err = app.ApplySync(prepare().PlanID, true)
	check(err)
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("file still present: %v", err)
	}

	check(os.WriteFile(src, []byte("new"), 0600))
	stale := prepare()
	// A different vault is now mounted under the same drive path.
	check(os.Rename(vaultPath, vaultPath+".original"))
	check(vault.InitTape(vaultPath, "another-test-password"))
	if _, err := app.ApplySync(stale.PlanID, false); !errors.Is(err, ErrUSBDisconnected) {
		t.Fatalf("changed USB: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("unexpected write on a different drive: %v", err)
	}
}
