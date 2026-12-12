package syncEngine

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SyncFolders выполняет полную однонаправленную синхронизацию из srcDir в dstDir.
// cachePath — путь к локальному кешу ПК (%AppData%\USB-SYNC\local_cache.bin).
// usbManifestPath — путь к манифесту на флешке (E:\.usb_sync_data\.usb_sync_manifest.bin).
// isPush = true для «Влить данные» (ПК -> Флешка), false для «Получить» (Флешка -> ПК).
func SyncFolders(
	ctx context.Context,
	srcDir string,
	dstDir string,
	cachePath string,
	usbManifestPath string,
	isPush bool,
) (SyncStats, error) {
	return SyncFoldersWithBase(ctx, srcDir, dstDir, cachePath, usbManifestPath, "", isPush)
}

// SyncFoldersWithBase обновляет общую базу только после успешной записи обоих снимков.
func SyncFoldersWithBase(ctx context.Context, srcDir, dstDir, cachePath, usbManifestPath, basePath string, isPush bool) (SyncStats, error) {
	var stats SyncStats

	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return stats, err
	}

	localCache, err := LoadManifest(cachePath)
	if err != nil {
		localCache = &Manifest{Entries: make(map[string]FileEntry)}
	}

	usbManifest, err := readManifest(usbManifestPath)
	if err != nil {
		if !os.IsNotExist(err) || !isPush {
			return stats, err
		}
		usbManifest = &Manifest{Entries: make(map[string]FileEntry)}
	}
	if !isPush && usbManifest.MetadataOnly {
		return stats, ErrMetadataOnly
	}

	var srcMap, dstMap map[string]FileEntry
	scanStart := time.Now().UnixNano()

	if isPush {
		// Push: Source = ПК (с гибридным кешем), Target = Флешка
		srcMap, err = ScanDirectory(ctx, srcDir, localCache.Entries, localCache.ScanTimeUnix)
		if err != nil {
			return stats, err
		}
		dstMap, err = ScanDirectory(ctx, dstDir, usbManifest.Entries, usbManifest.ScanTimeUnix)
		if err != nil {
			return stats, err
		}
	} else {
		// Pull: Source = Флешка, Target = ПК (с гибридным кешем)
		srcMap, err = ScanDirectory(ctx, srcDir, usbManifest.Entries, usbManifest.ScanTimeUnix)
		if err != nil {
			return stats, err
		}
		dstMap, err = ScanDirectory(ctx, dstDir, localCache.Entries, localCache.ScanTimeUnix)
		if err != nil {
			return stats, err
		}
	}

	plan := BuildSyncPlan(srcMap, dstMap)

	// Выполняем в безопасном порядке:
	// 1) Delete -> 2) Move -> 3) Update / Create
	ordered := orderOperations(plan)

	for _, op := range ordered {
		if err := ctx.Err(); err != nil {
			return stats, err
		}

		switch op.Action {
		case ActionSkip:
			stats.Skipped++

		case ActionDelete:
			dstFull := filepath.Join(dstDir, filepath.FromSlash(op.RelPath))
			if err := os.Remove(dstFull); err != nil && !os.IsNotExist(err) {
				return stats, err
			}
			removeEmptyParents(filepath.Dir(dstFull), dstDir)
			stats.Deleted++

		case ActionMove:
			oldFull := filepath.Join(dstDir, filepath.FromSlash(op.OldPath))
			newFull := filepath.Join(dstDir, filepath.FromSlash(op.RelPath))
			if err := os.MkdirAll(filepath.Dir(newFull), 0o700); err != nil {
				return stats, err
			}
			if err := os.Rename(oldFull, newFull); err != nil {
				return stats, err
			}
			removeEmptyParents(filepath.Dir(oldFull), dstDir)
			stats.Moved++

		case ActionUpdate:
			srcFull := filepath.Join(srcDir, filepath.FromSlash(op.RelPath))
			dstFull := filepath.Join(dstDir, filepath.FromSlash(op.RelPath))
			if err := copyFileStreamAtomic(ctx, srcFull, dstFull, op.Entry.ModTimeUnix); err != nil {
				return stats, err
			}
			stats.Updated++

		case ActionCreate:
			srcFull := filepath.Join(srcDir, filepath.FromSlash(op.RelPath))
			dstFull := filepath.Join(dstDir, filepath.FromSlash(op.RelPath))
			if err := copyFileStreamAtomic(ctx, srcFull, dstFull, op.Entry.ModTimeUnix); err != nil {
				return stats, err
			}
			stats.Created++
		}
	}

	// После успешного переноса всех файлов сохраняем актуальный снимок состояния
	nextRev := usbManifest.Revision + 1
	finalSnap := &Manifest{
		ScanTimeUnix: scanStart,
		Revision:     nextRev,
		Entries:      srcMap,
	}

	if err := SaveManifest(usbManifestPath, finalSnap); err != nil {
		return stats, err
	}
	if err := SaveManifest(cachePath, finalSnap); err != nil {
		return stats, err
	}
	if basePath != "" {
		if err := ctx.Err(); err != nil {
			return stats, err
		}
		if err := SaveBaseManifest(basePath, finalSnap); err != nil {
			return stats, err
		}
	}

	return stats, nil
}

func orderOperations(ops []SyncOperation) []SyncOperation {
	ordered := make([]SyncOperation, 0, len(ops))
	for _, action := range []ActionType{ActionDelete, ActionMove, ActionUpdate, ActionCreate, ActionSkip} {
		for _, op := range ops {
			if op.Action == action {
				ordered = append(ordered, op)
			}
		}
	}
	return ordered
}

// copyFileStreamAtomic потоково копирует файл порциями по 32 КБ во временный файл,
// синхронизирует на диск и атомарно заменяет целевой файл.
func copyFileStreamAtomic(ctx context.Context, srcPath, dstPath string, modTimeUnix int64) error {
	return copyFileChecked(ctx, srcPath, dstPath, modTimeUnix, nil)
}

func copyFileChecked(ctx context.Context, srcPath, dstPath string, modTimeUnix int64, beforeReplace func(string) error) error {
	dstFolder := filepath.Dir(dstPath)
	if err := os.MkdirAll(dstFolder, 0o700); err != nil {
		return err
	}

	srcFile, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	tmpFile, err := os.CreateTemp(dstFolder, ".tmp-sync-*")
	if err != nil {
		return err
	}
	tmpName := tmpFile.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpName)
		}
	}()

	buf := make([]byte, streamBufferSize)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, readErr := srcFile.Read(buf)
		if n > 0 {
			if _, writeErr := tmpFile.Write(buf[:n]); writeErr != nil {
				return writeErr
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}

	if err := tmpFile.Sync(); err != nil {
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}

	if modTimeUnix > 0 {
		t := time.Unix(0, modTimeUnix)
		_ = os.Chtimes(tmpName, t, t)
	}

	if beforeReplace != nil {
		if err := beforeReplace(tmpName); err != nil {
			return err
		}
	}
	if err := os.Rename(tmpName, dstPath); err != nil {
		return err
	}

	cleanup = false
	return nil
}

// removeEmptyParents поднимается вверх от удалённого/перенесённого файла и удаляет опустевшие папки.
func removeEmptyParents(dir, stopRoot string) {
	cleanStop := filepath.Clean(stopRoot)
	curr := filepath.Clean(dir)

	for curr != cleanStop && strings.HasPrefix(curr, cleanStop) {
		entries, err := os.ReadDir(curr)
		if err != nil || len(entries) > 0 {
			return
		}
		_ = os.Remove(curr)
		parent := filepath.Dir(curr)
		if parent == curr {
			break
		}
		curr = parent
	}
}
