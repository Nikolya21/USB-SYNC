package syncEngine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"time"
)

var ErrStalePlan = errors.New("план устарел, проверьте изменения заново")

// Apply выполняет только операции предпросмотра. checkBinding повторно проверяет
// подключённое хранилище после долгих сканирований, до записи файлов и снимков.
func (p *PreparedSync) Apply(ctx context.Context, localDir, usbDir, basePath, cachePath string, checkBinding func() error) (SyncStats, error) {
	var stats SyncStats
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	if p == nil || p.Base == nil || p.Local == nil || p.Remote == nil || p.Target == nil ||
		len(p.Plan.Conflicts) != 0 || len(p.Plan.Operations) == 0 {
		return stats, ErrStalePlan
	}
	remotePath := filepath.Join(usbDir, ManifestFileName)
	checkHistory := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if checkBinding != nil {
			if err := checkBinding(); err != nil {
				return err
			}
		}
		base, err := LoadBaseManifest(basePath)
		if err != nil {
			return fmt.Errorf("%w: история ПК: %w", ErrStalePlan, err)
		}
		remote, err := readManifest(remotePath)
		if err != nil {
			return fmt.Errorf("%w: манифест USB: %w", ErrStalePlan, err)
		}
		if !sameManifest(base, p.Base) || !sameManifest(remote, p.Remote) {
			return ErrStalePlan
		}
		return ctx.Err()
	}
	if err := checkHistory(); err != nil {
		return stats, err
	}
	if p.Remote.MetadataOnly {
		return stats, ErrMetadataOnly
	}
	if p.Remote.Revision == ^uint32(0) {
		return stats, errors.New("исчерпан диапазон ревизий USB")
	}
	if _, err := verifiedFiles(ctx, localDir, p.Local.Entries); err != nil {
		return stats, err
	}
	if _, err := verifiedFiles(ctx, usbDir, p.Remote.Entries); err != nil {
		return stats, err
	}
	if err := checkHistory(); err != nil {
		return stats, err
	}

	// Удаления освобождают пути при замене файла каталогом и наоборот.
	for _, deleting := range []bool{true, false} {
		for _, op := range p.Plan.Operations {
			if deleting != (op.Action == DeleteLocal || op.Action == DeleteRemote) {
				continue
			}
			if err := ctx.Err(); err != nil {
				return stats, err
			}
			if err := p.applyChange(ctx, localDir, usbDir, op, &stats); err != nil {
				return stats, fmt.Errorf("%s: %w", op.Path, err)
			}
		}
	}

	// Время изменения на FAT может отличаться. Сохраняем реальные метаданные сторон.
	start := time.Now().UnixNano()
	local, err := verifiedFiles(ctx, localDir, p.Target)
	if err != nil {
		return stats, err
	}
	remote, err := verifiedFiles(ctx, usbDir, p.Target)
	if err != nil {
		return stats, err
	}
	if err := checkHistory(); err != nil {
		return stats, err
	}
	snapshot := &Manifest{Revision: p.Remote.Revision + 1, ScanTimeUnix: start, Entries: remote}
	if err := SaveManifest(remotePath, snapshot); err != nil {
		return stats, err
	}
	snapshot.Entries = local
	if err := SaveManifest(cachePath, snapshot); err != nil {
		return stats, err
	}
	if err := ctx.Err(); err != nil {
		return stats, err
	}
	return stats, SaveBaseManifest(basePath, snapshot)
}

func sameManifest(a, b *Manifest) bool {
	return a.Revision == b.Revision && a.MetadataOnly == b.MetadataOnly &&
		a.ScanTimeUnix == b.ScanTimeUnix && maps.Equal(a.Entries, b.Entries)
}

func verifiedFiles(ctx context.Context, dir string, expected map[string]FileEntry) (map[string]FileEntry, error) {
	actual, err := ScanDirectory(ctx, dir, nil, 0)
	if err != nil {
		return nil, err
	}
	if !maps.EqualFunc(actual, expected, func(a, b FileEntry) bool {
		return a.Size == b.Size && a.ContentHash == b.ContentHash
	}) {
		return nil, fmt.Errorf("%w: %s", ErrStalePlan, dir)
	}
	return actual, nil
}

func (p *PreparedSync) applyChange(ctx context.Context, localDir, usbDir string, op PlannedChange, stats *SyncStats) error {
	src, dst := localDir, usbDir
	files := p.Remote.Entries
	if op.Action == Download || op.Action == DeleteLocal {
		src, dst = usbDir, localDir
		files = p.Local.Entries
	}
	rel := filepath.FromSlash(op.Path)
	if !filepath.IsLocal(rel) {
		return ErrStalePlan
	}
	// ScanDirectory пропускает ссылки. Новый файл нельзя создавать через
	// подменённый каталог, даже если на момент сканирования путь был свободен.
	for parent := filepath.Dir(rel); ; parent = filepath.Dir(parent) {
		info, err := os.Lstat(filepath.Join(dst, parent))
		if err == nil && !info.IsDir() {
			return ErrStalePlan
		}
		if err != nil && (!os.IsNotExist(err) || parent == ".") {
			return err
		}
		if parent == "." {
			break
		}
	}
	path := filepath.Join(dst, rel)
	old, exists := files[op.Path]
	checkDestination := func() error {
		info, err := os.Lstat(path)
		if !exists && os.IsNotExist(err) {
			return ctx.Err()
		}
		if err != nil || !exists || !info.Mode().IsRegular() {
			return ErrStalePlan
		}
		return checkHash(ctx, path, old)
	}
	switch op.Action {
	case DeleteLocal, DeleteRemote:
		if !exists {
			return ErrStalePlan
		}
		if err := checkDestination(); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		removeEmptyParents(filepath.Dir(path), dst)
		stats.Deleted++
	case Upload, Download:
		entry, ok := p.Target[op.Path]
		if !ok {
			return ErrStalePlan
		}
		err := copyFileChecked(ctx, filepath.Join(src, rel), path, entry.ModTimeUnix, func(tmp string) error {
			if err := checkHash(ctx, tmp, entry); err != nil {
				return err
			}
			return checkDestination()
		})
		if err != nil {
			return err
		}
		if exists {
			stats.Updated++
		} else {
			stats.Created++
		}
	default:
		return ErrStalePlan
	}
	return nil
}

func checkHash(ctx context.Context, path string, expected FileEntry) error {
	hash, err := computeFileSHA256Stream(ctx, path)
	if err != nil {
		return err
	}
	if hash != expected.ContentHash {
		return ErrStalePlan
	}
	return ctx.Err()
}
