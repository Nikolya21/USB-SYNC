package syncEngine

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

var (
	ErrSpace     = errors.New("недостаточно места")
	ErrConflict  = errors.New("сначала разрешите конфликты")
	ErrPlan      = errors.New("план не соответствует исходным снимкам")
	ErrStalePlan = errors.New("данные изменились, проверьте изменения заново")
	ErrConfirm   = errors.New("подтвердите удаление файлов")
	ErrRecovery  = errors.New("обнаружена незавершённая операция. Сохраните обе копии и проверьте папку " + workDir)
	ErrPath      = errors.New("неподдерживаемый путь или тип файла")
)

type Paths struct {
	Local, USB, Base string
}

type Summary struct {
	Operations []PlannedChange
	Bytes      int64
	Deletes    int
	Publish    bool
	UpdateBase bool
}

type entry = FileEntry
type tree = map[string]entry

func same(a, b entry) bool {
	return a.Directory == b.Directory && a.Size == b.Size && a.ContentHash == b.ContentHash
}

func equal(a, b tree, path string) bool {
	left, ok := a[path]
	right, exists := b[path]
	return ok == exists && (!ok || same(left, right))
}

// Describe checks the contract of the supplied plan. Only operations shown
// here can be executed. A metadata-only USB needs a first physical copy,
// including files the planner correctly considered logically equal.
func Describe(p *PreparedSync) (Summary, error) {
	var s Summary
	if p == nil || p.Base == nil || p.Local == nil || p.Remote == nil {
		return s, ErrPlan
	}
	if len(p.Plan.Conflicts) > 0 {
		return s, ErrConflict
	}
	if p.Remote.Revision < p.Base.Revision ||
		p.Remote.Revision == p.Base.Revision && !maps.EqualFunc(p.Base.Entries, p.Remote.Entries, same) {
		return s, ErrStalePlan
	}
	local, remote := p.Local.Entries, p.Remote.Entries
	if p.Base.Revision == 0 && len(p.Base.Entries) == 0 && p.Remote.Revision > 0 && len(local) != 0 {
		return s, ErrStalePlan
	}
	paths := make(map[string]bool)
	names := make(nameIndex)
	for _, snapshot := range []tree{p.Base.Entries, local, remote, p.Target} {
		if snapshot == nil {
			return s, ErrPlan
		}
		for path, e := range snapshot {
			if path != e.RelPath || e.Size < 0 {
				return s, ErrPlan
			}
			if err := names.add(path, e.Directory); err != nil {
				return s, err
			}
			paths[path] = true
		}
	}

	if invalidParent(p.Target) != "" {
		return s, ErrPlan
	}
	actions := make(map[string]PlanAction)
	for _, op := range p.Plan.Operations {
		if !paths[op.Path] || actions[op.Path] != "" || op.Action == "" {
			return s, ErrPlan
		}
		actions[op.Path] = op.Action
	}
	s.Publish = p.Remote.MetadataOnly
	s.Operations = make([]PlannedChange, 0, len(actions))
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		action := actions[path]
		// A transfer can only replace an unchanged destination. An omitted,
		// reversed or fabricated operation must never become a write.
		switch action {
		case "":
			if !equal(local, remote, path) || !equal(local, p.Target, path) {
				return s, ErrPlan
			}
		case Download, DeleteLocal:
			_, exists := remote[path]
			if exists != (action == Download) || !equal(p.Base.Entries, local, path) || !equal(remote, p.Target, path) {
				return s, ErrPlan
			}
			if p.Remote.MetadataOnly {
				return s, ErrMetadataOnly
			}
		case Upload, DeleteRemote:
			_, exists := local[path]
			if exists != (action == Upload) || !equal(p.Base.Entries, remote, path) || !equal(local, p.Target, path) {
				return s, ErrPlan
			}
			s.Publish = true
		default:
			return s, ErrPlan
		}
		if action != "" && equal(local, remote, path) {
			return s, ErrPlan
		}
		if p.Remote.MetadataOnly {
			if _, ok := p.Target[path]; ok {
				action = Upload
			}
		}
		if action == "" {
			continue
		}
		if action == DeleteRemote || action == DeleteLocal {
			s.Deletes++
		} else {
			size := p.Target[path].Size
			if size > math.MaxInt64-s.Bytes {
				return s, ErrPlan
			}
			s.Bytes += size
		}
		s.Operations = append(s.Operations, PlannedChange{Path: path, Action: action})
	}
	// Create parents first. Remove children before their parent.
	slices.SortStableFunc(s.Operations, func(a, b PlannedChange) int {
		delA := a.Action == DeleteLocal || a.Action == DeleteRemote
		delB := b.Action == DeleteLocal || b.Action == DeleteRemote
		if delA && delB {
			return strings.Compare(b.Path, a.Path)
		}
		if delA {
			return 1
		}
		if delB {
			return -1
		}
		return strings.Compare(a.Path, b.Path)
	})
	if s.Publish && p.Remote.Revision == math.MaxUint32 {
		return s, errors.New("исчерпан диапазон ревизий USB")
	}
	s.UpdateBase = s.Publish || p.Base.Revision != p.Remote.Revision
	return s, nil
}

// Require a single spelling and type for every Windows path component.
// Changing a file into a directory (or vice versa) needs a separate plan.
type nameIndex map[string]string

func (n nameIndex) add(path string, dir bool) error {
	if !validPath(path) {
		return fmt.Errorf("%w: %q", ErrPath, path)
	}
	for {
		key := strings.ToUpper(path)
		exact := path
		if dir {
			exact += "/"
		}
		if other, ok := n[key]; ok {
			if other != exact {
				return fmt.Errorf("%w: %q / %q", ErrPath, other, exact)
			}
			return nil
		}
		n[key] = exact
		i := strings.LastIndexByte(path, '/')
		if i < 0 {
			return nil
		}
		path = path[:i]
		dir = true
	}
}

// Allow no credit for planned deletions. The old bytes survive until commit.
// This is a lower bound. Allocation units, metadata and concurrent writes mean
// that only a successful stage of every file can establish sufficient space.
func checkSpace(paths Paths, summary Summary, target tree, available func(string) (uint64, error)) error {
	var uploads, downloads uint64
	for _, op := range summary.Operations {
		switch op.Action {
		case Upload:
			uploads += uint64(target[op.Path].Size)
		case Download:
			downloads += uint64(target[op.Path].Size)
		}
	}
	for _, side := range []struct {
		dir  string
		need uint64
	}{{paths.Local, downloads}, {paths.USB, uploads}} {
		if side.need == 0 {
			continue
		}
		free, err := available(side.dir)
		if err != nil {
			return fmt.Errorf("не удалось проверить свободное место в %s: %w", side.dir, err)
		}
		if free < side.need {
			return fmt.Errorf("%w в %s. Требуется минимум %d байт, доступно %d", ErrSpace, side.dir, side.need, free)
		}
	}
	return nil
}
