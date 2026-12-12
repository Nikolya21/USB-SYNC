package syncEngine

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const streamBufferSize = 32 * 1024 // 32 КБ на буфер при потоковом чтении

// ScanDirectory сканирует корневую директорию и возвращает карту актуальных файлов.
// Если передан кеш previousEntries и lastScanUnixNano, неизменённые файлы старше 2 секунд
// не перечитываются с диска.
func ScanDirectory(
	ctx context.Context,
	rootDir string,
	previousEntries map[string]FileEntry,
	lastScanUnixNano int64,
) (map[string]FileEntry, error) {
	return scan(ctx, rootDir, previousEntries, lastScanUnixNano, false)
}

// The legacy mirror only understands files. The reviewed planner also tracks
// directory presence, independent of timestamp and child count.
func scanWorkspace(ctx context.Context, dir string) (tree, error) {
	return scan(ctx, dir, nil, 0, true)
}

func scan(ctx context.Context, rootDir string, previousEntries tree, lastScanUnixNano int64, includeDirs bool) (tree, error) {
	result := make(map[string]FileEntry)
	cleanRoot := filepath.Clean(rootDir)

	err := filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		if fullPath == cleanRoot {
			return nil
		}
		name := d.Name()
		if includeDirs {
			rel, err := filepath.Rel(cleanRoot, fullPath)
			if err != nil {
				return err
			}
			path := filepath.ToSlash(rel)
			info, err := d.Info()
			if err != nil {
				return err
			}
			if link(info) {
				return fmt.Errorf("%w: %s", ErrPath, path)
			}
			if (path == FolderMarkerName || path == ManifestFileName) && info.Mode().IsRegular() {
				return nil
			}
			if !validPath(path) {
				return fmt.Errorf("%w: %s", ErrPath, path)
			}
			if info.IsDir() {
				result[path] = directory(path)
				return nil
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%w: %s", ErrPath, path)
			}
		}
		// Игнорируем служебные файлы приложения и временные файлы атомарной записи
		if name == ManifestFileName || name == FolderMarkerName || !includeDirs && strings.HasPrefix(name, ".tmp-") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return nil
		}

		relOS, err := filepath.Rel(cleanRoot, fullPath)
		if err != nil {
			return err
		}
		relPath := filepath.ToSlash(relOS)

		size := info.Size()
		modTimeNano := info.ModTime().UnixNano()

		// Гибридная проверка: если путь, размер и время модификации совпали с кешем,
		// а файл не менялся в окно 2 секунд вокруг прошлого сканирования — берём хеш из кеша.
		if previousEntries != nil {
			if cached, ok := previousEntries[relPath]; ok {
				if cached.Size == size && cached.ModTimeUnix == modTimeNano && !isWithinRacyWindow(modTimeNano, lastScanUnixNano) {
					result[relPath] = cached
					return nil
				}
			}
		}

		hash, err := computeFileSHA256Stream(ctx, fullPath)
		if err != nil {
			return err
		}

		result[relPath] = FileEntry{
			RelPath:     relPath,
			ContentHash: hash,
			Size:        size,
			ModTimeUnix: modTimeNano,
		}
		return nil
	})

	if err != nil {
		return nil, err
	}
	return result, nil
}

func isWithinRacyWindow(fileModNano, lastScanNano int64) bool {
	if lastScanNano == 0 {
		return true
	}
	diff := lastScanNano - fileModNano
	if diff < 0 {
		diff = -diff
	}
	return diff < int64(racyWindowSeconds)*1_000_000_000
}

// computeFileSHA256Stream потоково вычисляет SHA-256 файла с проверкой отмены контекста.
func computeFileSHA256Stream(ctx context.Context, filePath string) ([32]byte, error) {
	var zero [32]byte
	f, err := os.Open(filePath)
	if err != nil {
		return zero, err
	}
	defer f.Close()

	h := sha256.New()
	buf := make([]byte, streamBufferSize)

	for {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return zero, readErr
		}
	}

	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return sum, nil
}
