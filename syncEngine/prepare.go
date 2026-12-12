package syncEngine

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"time"
)

var ErrRemoteBehindBase = errors.New("ревизия USB старше последней согласованной ревизии ПК")

// PreparedSync хранит снимки в Go. Target отсутствует до разрешения всех конфликтов.
type PreparedSync struct {
	Base, Local, Remote *Manifest
	Plan                ThreeWayPlan
	Target              map[string]FileEntry
}

// PrepareSync строит план по опубликованному состоянию USB без записи на диск.
func PrepareSync(ctx context.Context, localDir, usbDir, basePath, executable string) (*PreparedSync, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	base, err := LoadBaseManifest(basePath)
	if err != nil {
		return nil, fmt.Errorf("история ПК: %w", err)
	}
	remote, err := readManifest(filepath.Join(usbDir, ManifestFileName))
	if err != nil {
		return nil, fmt.Errorf("манифест USB: %w", err)
	}
	if remote.Revision < base.Revision {
		return nil, ErrRemoteBehindBase
	}

	inferParents(base.Entries)
	inferParents(remote.Entries)
	// Редактор может сохранить размер и время файла при замене содержимого.
	local := &Manifest{ScanTimeUnix: time.Now().UnixNano()}
	local.Entries, err = scanWorkspace(ctx, localDir)
	if err != nil {
		return nil, fmt.Errorf("сканирование папки ПК: %w", err)
	}
	if base.Revision == 0 && len(base.Entries) == 0 && remote.Revision > 0 {
		if remote.MetadataOnly {
			return nil, ErrMetadataOnly
		}
		if len(local.Entries) > 0 {
			return nil, errors.New("перед первым получением файлов переместите новые файлы из выбранной папки в другую папку")
		}
	}
	plan, err := planTree(ctx, executable, ThreeWayRequest{
		Base: base.Entries, Local: local.Entries, Remote: remote.Entries,
	})
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prepared := &PreparedSync{Base: base, Local: local, Remote: remote, Plan: plan}
	if len(plan.Conflicts) != 0 {
		return prepared, nil
	}

	// За основу берём USB. Download и DeleteLocal уже отражены в этом снимке.
	prepared.Target = maps.Clone(remote.Entries)
	for _, op := range plan.Operations {
		switch op.Action {
		case Upload:
			entry, ok := local.Entries[op.Path]
			if !ok {
				return nil, fmt.Errorf("в плане нет локального источника для %q", op.Path)
			}
			prepared.Target[op.Path] = entry
		case DeleteRemote:
			delete(prepared.Target, op.Path)
		}
	}
	if conflict := invalidParent(prepared.Target); conflict != "" {
		prepared.Plan = ThreeWayPlan{Operations: []PlannedChange{}, Conflicts: []PlanConflict{{Path: conflict, Kind: "file_directory"}}}
		prepared.Target = nil
	}
	return prepared, nil
}
