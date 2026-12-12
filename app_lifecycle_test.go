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

func TestDesktopLifecycle(t *testing.T) {
	if os.Getenv("SYNC_CORE_EXE") == "" {
		t.Skip("requires the C++ planner")
	}
	usb := t.TempDir()
	data := filepath.Join(usb, defaultUSBDataDir)
	var serial uint32 = 123
	multiple := false
	probe := func() medium {
		if multiple {
			return medium{Multiple: true}
		}
		return observe(usb, serial)
	}
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	write := func(dir, name, body string) {
		t.Helper()
		check(os.WriteFile(filepath.Join(dir, name), []byte(body), 0600))
	}
	expect := func(dir, name, want string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name))
		check(err)
		if string(data) != want {
			t.Fatalf("%s: %s vs %s", name, data, want)
		}
	}
	type computer struct {
		app        *App
		cfg, local string
	}
	start := func(name string) computer {
		cfg, local := t.TempDir(), t.TempDir()
		store, err := folders.NewTrackedFolderStore([]byte("test"+name), filepath.Join(cfg, "lock.json"), folderMarkerFileName)
		check(err)
		app := NewApp(store)
		app.ctx = t.Context()
		app.currentPC = pc.NewPCInfo("Model", name, "", "", name, name, name)
		app.probe = probe
		app.chooseFolder = func() (string, error) { return local, nil }
		return computer{app, cfg, local}
	}
	connect := func(c computer) {
		t.Helper()
		t.Setenv("AppData", c.cfg)
		t.Setenv("XDG_CONFIG_HOME", c.cfg)
		c.app.poll(true)
	}
	preview := func(c computer) SyncPreview {
		t.Helper()
		p, err := c.app.PrepareSync()
		check(err)
		return p
	}
	apply := func(c computer, p SyncPreview, rev uint32) {
		t.Helper()
		res, err := c.app.ApplySync(p.PlanID, true)
		check(err)
		if res.Revision != rev || res.Warning != "" {
			t.Fatal(res)
		}
	}
	one, two := start("one"), start("two")
	write(one.local, "a", "A0")
	write(one.local, "b", "B0")
	connect(one)
	if one.app.GetUSBAuthState().Status != "uninitialized" {
		t.Fatal("missing initialization")
	}
	check(one.app.InitVaultPassword("test-password"))
	if !errors.Is(one.app.InitVaultPassword("again"), vault.ErrAlreadyInitialized) {
		t.Fatal("reinitialization allowed")
	}
	link, err := one.app.SelectAndLockFolder()
	check(err)
	if !link.Locked || !link.MetadataOnly {
		t.Fatal(link)
	}
	seed := preview(one)
	if seed.Bytes != 4 || len(seed.Plan.Operations) != 2 {
		t.Fatal(seed)
	}
	apply(one, seed, 2)
	connect(two)
	if err := two.app.AuthorizeCurrentPC("bad"); !errors.Is(err, vault.ErrInvalidPassword) {
		t.Fatal(err)
	}
	check(two.app.AuthorizeCurrentPC("test-password"))
	_, records, err := vault.LoadAllRecords(filepath.Join(usb, vault.VaultFileName))
	check(err)
	if len(records) != 2 || records[0].FolderPath != "" || records[1].FolderPath != "" {
		t.Fatal("unexpected registry", records)
	}
	link, err = two.app.SelectAndLockFolder()
	check(err)
	if !link.FirstDownload || link.Blocked != "" {
		t.Fatal(link)
	}
	pull := preview(two)
	if !pull.FirstDownload || pull.Publish || pull.Deletes != 0 {
		t.Fatal(pull)
	}
	apply(two, pull, 2)
	expect(two.local, "b", "B0")
	write(one.local, "a", "A1")
	write(two.local, "b", "B1")
	connect(one)
	apply(one, preview(one), 3)
	connect(two)
	mixed := preview(two)
	if len(mixed.Plan.Operations) != 2 {
		t.Fatal(mixed)
	}
	apply(two, mixed, 4)
	connect(one)
	apply(one, preview(one), 4)
	for _, dir := range []string{one.local, two.local, data} {
		expect(dir, "a", "A1")
		expect(dir, "b", "B1")
	}
	if p := preview(one); p.PlanID != "" {
		t.Fatal(p)
	}
	write(one.local, "a", "A2")
	p := preview(one)
	serial++
	if _, err := one.app.ApplySync(p.PlanID, false); !errors.Is(err, ErrUSBDisconnected) {
		t.Fatalf("volume changed %v", err)
	}
	expect(data, "a", "A1")
	connect(one)
	p = preview(one)
	multiple = true
	one.app.poll(false)
	if one.app.GetUSBAuthState().Status != "error" || one.app.prepared != nil || one.app.IsUSBConnected() {
		t.Fatal("multiple drives accepted")
	}
	if _, err := one.app.ApplySync(p.PlanID, false); err == nil {
		t.Fatal("old ID usable")
	}
	multiple = false
	connect(one)
	apply(one, preview(one), 5)
	write(two.local, "a", "A3")
	connect(two)
	blocked := preview(two)
	if blocked.PlanID != "" || len(blocked.Plan.Conflicts) != 1 {
		t.Fatal(blocked)
	}
	expect(two.local, "a", "A3")
	expect(data, "a", "A2")
	// Resolve explicitly by keeping both versions in the local workspace.
	write(two.local, "a-local", "A3")
	write(two.local, "a", "A2")
	apply(two, preview(two), 6)
	expect(data, "a-local", "A3")
	check(os.Remove(filepath.Join(two.local, "b")))
	deletion := preview(two)
	if deletion.Deletes != 1 {
		t.Fatal(deletion)
	}
	if _, err := two.app.ApplySync(deletion.PlanID, false); !errors.Is(err, engine.ErrConfirm) {
		t.Fatal(err)
	}
	expect(data, "b", "B1")
	apply(two, preview(two), 7)
	connect(one)
	apply(one, preview(one), 7)
	if _, err := os.Stat(filepath.Join(one.local, "b")); !os.IsNotExist(err) {
		t.Fatal("delete did not propagate")
	}
	expect(one.local, "a-local", "A3")
}
