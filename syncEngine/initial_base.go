package syncEngine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrInitialMismatch = errors.New("содержимое папки не совпадает с исходным снимком")
	ErrMetadataOnly    = errors.New("на флешке только снимок папки. Для получения файлов сначала запишите полную копию с исходного ПК")
)

// InitializeBaseManifest согласует папку с USB без переноса пользовательских файлов.
// Повторный вызов не заменяет историю локальными изменениями.
func InitializeBaseManifest(ctx context.Context, localDir, usbDir, basePath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := LoadBaseManifest(basePath); !errors.Is(err, ErrBaseManifestNotFound) {
		return err
	}
	remotePath := filepath.Join(usbDir, ManifestFileName)
	remote, err := readManifest(remotePath)
	first := errors.Is(err, os.ErrNotExist)
	if err != nil && !first {
		return err
	}
	start := time.Now().UnixNano()
	local, err := scanWorkspace(ctx, localDir)
	if err != nil {
		return err
	}
	if !first {
		inferParents(remote.Entries)
	}
	if first || !remote.MetadataOnly {
		// В старом режиме манифест был лишь кешем. Проверяем реальные файлы.
		physical, err := scanWorkspace(ctx, usbDir)
		if err != nil {
			return err
		}
		if first {
			remote = &Manifest{Revision: 1, ScanTimeUnix: start, Entries: local, MetadataOnly: len(physical) == 0}
		}
		if !remote.MetadataOnly {
			if err := compareInitialFiles(physical, remote.Entries); err != nil {
				return err
			}
		}
	}
	// Revision zero is an explicit first download, never a set of deletions.
	if !first && len(local) == 0 && len(remote.Entries) > 0 {
		if remote.MetadataOnly {
			return ErrMetadataOnly
		}
		if remote.Revision == 0 {
			return ErrInvalidManifest
		}
		return SaveBaseManifest(basePath, &Manifest{Revision: 0, ScanTimeUnix: start, Entries: local})
	}
	if err := compareInitialFiles(local, remote.Entries); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if first {
		if err := SaveManifest(remotePath, remote); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return SaveBaseManifest(basePath, &Manifest{Revision: remote.Revision, ScanTimeUnix: start, Entries: local})
}

func compareInitialFiles(files, expected map[string]FileEntry) error {
	for path, entry := range expected {
		actual, ok := files[path]
		if !ok || !same(actual, entry) {
			return fmt.Errorf("%w: %s", ErrInitialMismatch, path)
		}
	}
	for path := range files {
		if _, ok := expected[path]; !ok {
			return fmt.Errorf("%w: %s", ErrInitialMismatch, path)
		}
	}
	return nil
}
