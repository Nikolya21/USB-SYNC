package syncEngine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if !modTime.IsZero() {
		_ = os.Chtimes(path, modTime, modTime)
	}
}

func TestSyncFullLifecycle_CreateUpdateMoveDelete(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()

	pcDir := filepath.Join(base, "PC_Folder")
	usbDir := filepath.Join(base, "USB_Folder")
	cachePath := filepath.Join(base, "cfg", "local_cache.bin")
	manifestPath := filepath.Join(usbDir, ManifestFileName)

	past := time.Now().Add(-10 * time.Second)

	// 1. Первичное наполнение ПК и Push на флешку (Create)
	writeTestFile(t, filepath.Join(pcDir, "docs", "plan.txt"), "План на 2026 год", past)
	writeTestFile(t, filepath.Join(pcDir, "media", "photo.bin"), "BINARY_IMAGE_CONTENT_123456", past)
	writeTestFile(t, filepath.Join(pcDir, "temp", "old.log"), "удаляемый лог", past)

	stats, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true)
	if err != nil {
		t.Fatalf("первый Push: %v", err)
	}
	if stats.Created != 3 || stats.Updated != 0 || stats.Moved != 0 || stats.Deleted != 0 {
		t.Fatalf("неверная статистика первого Push: %+v", stats)
	}

	// 2. Повторный Push без изменений -> всё должно попасть в Skipped (гибридный кеш)
	stats2, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true)
	if err != nil {
		t.Fatalf("повторный Push: %v", err)
	}
	if stats2.Skipped != 3 || stats2.Created != 0 || stats2.Updated != 0 {
		t.Fatalf("ожидались только Skipped=3, получено: %+v", stats2)
	}

	// 3. Комплексные изменения на ПК:
	// - media/photo.bin переносим в archive/2026/photo.bin без изменения (Move)
	// - docs/plan.txt редактируем (Update)
	// - temp/old.log удаляем (Delete)
	// - добавляем новый notes.md (Create)
	movedPhoto := filepath.Join(pcDir, "archive", "2026", "photo.bin")
	_ = os.MkdirAll(filepath.Dir(movedPhoto), 0o700)
	if err := os.Rename(filepath.Join(pcDir, "media", "photo.bin"), movedPhoto); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(pcDir, "docs", "plan.txt"), "Обновлённый план на 2026 год!", time.Now())
	_ = os.Remove(filepath.Join(pcDir, "temp", "old.log"))
	writeTestFile(t, filepath.Join(pcDir, "notes.md"), "Новые заметки", time.Now())

	stats3, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true)
	if err != nil {
		t.Fatalf("третий Push: %v", err)
	}
	if stats3.Moved != 1 || stats3.Updated != 1 || stats3.Deleted != 1 || stats3.Created != 1 {
		t.Fatalf("ожидалось Moved=1, Updated=1, Deleted=1, Created=1; получено: %+v", stats3)
	}

	// Проверяем, что на флешке файл переехал и пустые папки media/ и temp/ удалились
	if _, err := os.Stat(filepath.Join(usbDir, "archive", "2026", "photo.bin")); err != nil {
		t.Fatalf("перенесённый файл не найден на флешке: %v", err)
	}
	if _, err := os.Stat(filepath.Join(usbDir, "media")); !os.IsNotExist(err) {
		t.Fatal("пустая папка media должна была удалиться на флешке")
	}

	// 4. Проверка Pull на чистый второй ПК (Флешка -> Второй ПК)
	pc2Dir := filepath.Join(base, "PC2_Folder")
	pc2Cache := filepath.Join(base, "cfg2", "local_cache.bin")
	pullStats, err := SyncFolders(ctx, usbDir, pc2Dir, pc2Cache, manifestPath, false)
	if err != nil {
		t.Fatalf("Pull на второй ПК: %v", err)
	}
	if pullStats.Created != 3 {
		t.Fatalf("на чистый второй ПК должно скачаться 3 файла, получено: %+v", pullStats)
	}
}

func TestSyncContextCancellationOnUSBDisconnect(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // имитируем мгновенное выдёргивание флешки

	base := t.TempDir()
	pcDir := filepath.Join(base, "PC")
	usbDir := filepath.Join(base, "USB")
	writeTestFile(t, filepath.Join(pcDir, "file.txt"), "data", time.Now())

	_, err := SyncFolders(
		ctx,
		pcDir,
		usbDir,
		filepath.Join(base, "cache.bin"),
		filepath.Join(usbDir, ManifestFileName),
		true,
	)
	if err == nil {
		t.Fatal("ожидалась ошибка отмены context.Canceled при отключении USB")
	}
}

func BenchmarkSync_500Files_HybridCacheHit(b *testing.B) {
	ctx := context.Background()
	base := b.TempDir()
	pcDir := filepath.Join(base, "PC")
	usbDir := filepath.Join(base, "USB")
	cachePath := filepath.Join(base, "cache.bin")
	manifestPath := filepath.Join(usbDir, ManifestFileName)

	past := time.Now().Add(-30 * time.Second)
	for i := 0; i < 500; i++ {
		p := filepath.Join(pcDir, fmt.Sprintf("dir_%d", i%10), fmt.Sprintf("file_%d.txt", i))
		_ = os.MkdirAll(filepath.Dir(p), 0o700)
		_ = os.WriteFile(p, []byte("Содержимое тестового файла для бенчмарка синхронизации"), 0o600)
		_ = os.Chtimes(p, past, past)
	}

	// Первичная синхронизация прогревает кеш и манифест
	if _, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkSync_MoveLargeFile_20MB(b *testing.B) {
	ctx := context.Background()
	base := b.TempDir()
	pcDir := filepath.Join(base, "PC")
	usbDir := filepath.Join(base, "USB")
	cachePath := filepath.Join(base, "cache.bin")
	manifestPath := filepath.Join(usbDir, ManifestFileName)

	// Создаём файл 20 МБ
	bigData := make([]byte, 20*1024*1024)
	for i := range bigData {
		bigData[i] = byte(i % 251)
	}
	pathA := filepath.Join(pcDir, "folderA", "video.mp4")
	pathB := filepath.Join(pcDir, "folderB", "video.mp4")
	_ = os.MkdirAll(filepath.Dir(pathA), 0o700)
	_ = os.MkdirAll(filepath.Dir(pathB), 0o700)
	_ = os.WriteFile(pathA, bigData, 0o600)

	if _, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if i%2 == 0 {
			_ = os.Rename(pathA, pathB)
		} else {
			_ = os.Rename(pathB, pathA)
		}
		if _, err := SyncFolders(ctx, pcDir, usbDir, cachePath, manifestPath, true); err != nil {
			b.Fatal(err)
		}
	}
}
