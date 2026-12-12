package syncEngine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestApplySync(t *testing.T) {
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		t.Skip("set SYNC_CORE_EXE or run CTest")
	}
	ctx := t.Context()
	local, usb, cfg := t.TempDir(), t.TempDir(), t.TempDir()
	base := filepath.Join(cfg, "base_manifest.bin")
	cache := filepath.Join(cfg, "local_cache.bin")
	remote := filepath.Join(usb, ManifestFileName)
	past := time.Unix(100, 0)
	for _, name := range []string{"up", "down", "gone-pc", "gone-usb"} {
		writeTestFile(t, filepath.Join(local, name), "v1", past)
	}
	if err := InitializeBaseManifest(ctx, local, usb, base); err != nil {
		t.Fatal(err)
	}
	prepare := func() *PreparedSync {
		t.Helper()
		p, err := PrepareSync(ctx, local, usb, base, exe)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	apply := func(p *PreparedSync) error {
		t.Helper()
		_, err := p.Apply(ctx, local, usb, base, cache, nil)
		return err
	}
	if err := apply(prepare()); !errors.Is(err, ErrStalePlan) {
		t.Fatalf("пустой план: %v", err)
	}
	writeTestFile(t, filepath.Join(local, "up"), "v2", past)
	if err := apply(prepare()); !errors.Is(err, ErrMetadataOnly) {
		t.Fatalf("снимок без файлов: %v", err)
	}

	// Второй ПК публикует свою версию, не меняя базу первого ПК.
	other := t.TempDir()
	writeTestFile(t, filepath.Join(other, "up"), "v1", past)
	writeTestFile(t, filepath.Join(other, "down"), "v2", past)
	writeTestFile(t, filepath.Join(other, "gone-pc"), "v1", past)
	if _, err := SyncFolders(ctx, other, usb, filepath.Join(cfg, "other.bin"), remote, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(local, "gone-pc")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(local, "new"), "new", past)
	p := prepare()
	checkRejected := func(want error) {
		t.Helper()
		if err := apply(p); !errors.Is(err, want) {
			t.Fatalf("ожидалась ошибка %v, получено %v", want, err)
		}
		for _, path := range []string{filepath.Join(usb, "gone-pc"), filepath.Join(local, "gone-usb")} {
			if data, err := os.ReadFile(path); err != nil || string(data) != "v1" {
				t.Fatalf("файл изменён до проверки всего плана: %s, %v", path, err)
			}
		}
	}
	for _, path := range []string{filepath.Join(local, "down"), filepath.Join(usb, "up")} {
		writeTestFile(t, path, "v3", past)
		checkRejected(ErrStalePlan)
		if data, err := os.ReadFile(path); err != nil || string(data) != "v3" {
			t.Fatalf("правка после предпросмотра потеряна: %s, %v", path, err)
		}
		writeTestFile(t, path, "v1", past)
	}
	for path, original := range map[string]*Manifest{base: p.Base, remote: p.Remote} {
		changed := *original
		changed.Entries = map[string]FileEntry{}
		if err := SaveManifest(path, &changed); err != nil {
			t.Fatal(err)
		}
		checkRejected(ErrStalePlan)
		changed = *original
		changed.Revision++
		if err := SaveManifest(path, &changed); err != nil {
			t.Fatal(err)
		}
		checkRejected(ErrStalePlan)
		if err := SaveManifest(path, original); err != nil {
			t.Fatal(err)
		}
	}
	unlinked := errors.New("привязка изменилась")
	if _, err := p.Apply(ctx, local, usb, base, cache, func() error { return unlinked }); !errors.Is(err, unlinked) {
		t.Fatalf("смена привязки: %v", err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := p.Apply(canceled, local, usb, base, cache, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("отмена: %v", err)
	}
	stats, err := p.Apply(ctx, local, usb, base, cache, nil)
	if err != nil || stats.Created != 1 || stats.Updated != 2 || stats.Deleted != 2 {
		t.Fatalf("результат применения: %+v, %v", stats, err)
	}
	for _, dir := range []string{local, usb} {
		for name, want := range map[string]string{"up": "v2", "down": "v2", "new": "new"} {
			if data, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(data) != want {
				t.Fatalf("%s/%s: %q, %v", dir, name, data, err)
			}
		}
		for _, name := range []string{"gone-pc", "gone-usb"} {
			if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
				t.Fatalf("%s/%s не удалён: %v", dir, name, err)
			}
		}
	}
	next := prepare()
	if next.Base.Revision != 3 || next.Remote.Revision != 3 || len(next.Plan.Operations)+len(next.Plan.Conflicts) != 0 {
		t.Fatalf("ожидался согласованный снимок ревизии 3: %+v", next)
	}
	if err := apply(p); !errors.Is(err, ErrStalePlan) {
		t.Fatalf("повторное применение: %v", err)
	}
}

func TestApplyChangeAfterScan(t *testing.T) {
	ctx := t.Context()
	local, usb := t.TempDir(), t.TempDir()
	src := filepath.Join(local, "docs", "file")
	dst := filepath.Join(usb, "docs", "file")
	writeTestFile(t, src, "first", time.Time{})
	target, err := ScanDirectory(ctx, local, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(t.TempDir(), "state.bin")
	empty := &Manifest{Entries: map[string]FileEntry{}, Revision: 1}
	target["docs"] = directory("docs")
	if err := SaveBaseManifest(base, empty); err != nil {
		t.Fatal(err)
	}
	p := &PreparedSync{Base: empty, Local: &Manifest{Entries: target}, Remote: empty, Target: target, Plan: ThreeWayPlan{Operations: []PlannedChange{{"docs", Upload}, {"docs/file", Upload}}}}
	upload := func() error {
		if err := SaveManifest(filepath.Join(usb, ManifestFileName), empty); err != nil {
			t.Fatal(err)
		}
		_, err := p.Apply(ctx, local, usb, base, "", nil)
		return err
	}
	writeTestFile(t, src, "later", time.Time{})
	if err := upload(); !errors.Is(err, ErrStalePlan) {
		t.Fatalf("поменялся источник: %v", err)
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatalf("опубликованы неожиданные байты: %v", err)
	}
	writeTestFile(t, src, "first", time.Time{})
	writeTestFile(t, dst, "mine", time.Time{})
	if err := upload(); !errors.Is(err, ErrStalePlan) {
		t.Fatalf("появился новый файл: %v", err)
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "mine" {
		t.Fatalf("заменён новый файл: %q, %v", data, err)
	}
	t.Run("redirected parent", func(t *testing.T) {
		usb = t.TempDir()
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(usb, "docs")); err != nil {
			t.Skip(err)
		}
		if err := upload(); !errors.Is(err, ErrStalePlan) {
			t.Fatalf("каталог заменён ссылкой: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outside, "file")); !os.IsNotExist(err) {
			t.Fatalf("запись за пределами папки: %v", err)
		}
	})
}
