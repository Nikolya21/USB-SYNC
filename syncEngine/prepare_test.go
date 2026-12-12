package syncEngine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestPrepareSyncTwoPCs(t *testing.T) {
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		t.Skip("set SYNC_CORE_EXE or run CTest")
	}
	ctx := t.Context()
	a, b, usb := t.TempDir(), t.TempDir(), t.TempDir()
	baseA := filepath.Join(t.TempDir(), "base_manifest.bin")
	baseB := filepath.Join(t.TempDir(), "base_manifest.bin")
	remotePath := filepath.Join(usb, ManifestFileName)
	past := time.Unix(100, 0)
	for _, dir := range []string{a, b} {
		for _, path := range []string{"a.txt", "b.txt", "gone.txt", "old.txt"} {
			writeTestFile(t, filepath.Join(dir, path), "v1", past)
		}
	}
	if err := InitializeBaseManifest(ctx, a, usb, baseA); err != nil {
		t.Fatal(err)
	}
	if err := InitializeBaseManifest(ctx, b, usb, baseB); err != nil {
		t.Fatal(err)
	}
	idle, err := PrepareSync(ctx, b, usb, baseB, exe)
	if err != nil {
		t.Fatal(err)
	}
	if !idle.Remote.MetadataOnly || len(idle.Plan.Operations) != 0 ||
		len(idle.Plan.Conflicts) != 0 || len(idle.Target) != 4 {
		t.Fatalf("первичный снимок без копии файлов: %+v", idle.Plan)
	}

	writeTestFile(t, filepath.Join(a, "a.txt"), "A2", past)
	writeTestFile(t, filepath.Join(b, "b.txt"), "B2", past)
	if err := os.Remove(filepath.Join(a, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(b, "old.txt")); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(t.TempDir(), "cache.bin")
	if _, err := SyncFoldersWithBase(ctx, a, usb, cache, remotePath, baseA, true); err != nil {
		t.Fatal(err)
	}
	before := make(map[string]string)
	for _, path := range []string{baseB, remotePath, filepath.Join(b, "a.txt"), filepath.Join(usb, "b.txt")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		before[path] = string(data)
	}
	prepared, err := PrepareSync(ctx, b, usb, baseB, exe)
	if err != nil {
		t.Fatal(err)
	}
	want := []PlannedChange{{"a.txt", Download}, {"b.txt", Upload}, {"gone.txt", DeleteLocal}, {"old.txt", DeleteRemote}}
	if !slices.Equal(prepared.Plan.Operations, want) || len(prepared.Plan.Conflicts) != 0 {
		t.Fatalf("независимые изменения: %+v", prepared.Plan)
	}
	if prepared.Base.Revision != 1 || prepared.Remote.Revision != 2 || len(prepared.Target) != 2 ||
		prepared.Target["a.txt"] != prepared.Remote.Entries["a.txt"] ||
		prepared.Target["b.txt"] != prepared.Local.Entries["b.txt"] {
		t.Fatalf("неверное итоговое состояние: %+v", prepared.Target)
	}
	for path, original := range before {
		if data, err := os.ReadFile(path); err != nil || string(data) != original {
			t.Fatalf("предпросмотр изменил %s: %v", path, err)
		}
	}

	writeTestFile(t, filepath.Join(b, "a.txt"), "B3", past)
	blocked, err := PrepareSync(ctx, b, usb, baseB, exe)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(blocked.Plan.Conflicts, []PlanConflict{{"a.txt", "both_modified"}}) ||
		len(blocked.Plan.Operations) != 0 || blocked.Target != nil {
		t.Fatalf("конфликт не остановил подготовку: %+v", blocked.Plan)
	}
}

func TestPrepareSyncRequiresHistory(t *testing.T) {
	local, usb := t.TempDir(), t.TempDir()
	base := filepath.Join(t.TempDir(), "base_manifest.bin")
	exe := filepath.Join(t.TempDir(), "missing-planner")
	check := func(ctx context.Context, want error) {
		t.Helper()
		if plan, err := PrepareSync(ctx, local, usb, base, exe); plan != nil || !errors.Is(err, want) {
			t.Fatalf("план %v, ошибка %v, ожидалась %v", plan, err, want)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	check(ctx, context.Canceled)
	check(t.Context(), ErrBaseManifestNotFound)
	snapshot := &Manifest{Revision: 2, Entries: map[string]FileEntry{}}
	if err := SaveBaseManifest(base, snapshot); err != nil {
		t.Fatal(err)
	}
	check(t.Context(), os.ErrNotExist)
	remote := filepath.Join(usb, ManifestFileName)
	writeTestFile(t, remote, "broken", time.Time{})
	check(t.Context(), ErrInvalidManifest)
	snapshot.Revision = 1
	if err := SaveManifest(remote, snapshot); err != nil {
		t.Fatal(err)
	}
	check(t.Context(), ErrRemoteBehindBase)
}
