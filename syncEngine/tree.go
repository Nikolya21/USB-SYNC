package syncEngine

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

var directoryHash = sha256.Sum256([]byte("USB-SYNC/directory/v2"))

func directory(name string) FileEntry {
	return FileEntry{Directory: true, RelPath: name, ContentHash: directoryHash}
}

func inferParents(files tree) {
	for name := range files {
		for dir := path.Dir(name); dir != "."; dir = path.Dir(dir) {
			if _, ok := files[dir]; ok {
				break
			}
			files[dir] = directory(dir)
		}
	}
}

func invalidParent(files tree) string {
	var missing []string
	for k := range files {
		parent := path.Dir(k)
		if parent != "." && !files[parent].Directory {
			missing = append(missing, k)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	slices.Sort(missing)
	return missing[0]
}

// Give the C++ planner one logical leaf per directory. The reserved suffix
// cannot collide with a legal user file and is removed before any disk I/O.
func planTree(ctx context.Context, exe string, r ThreeWayRequest) (ThreeWayPlan, error) {
	const suffix = "/" + FolderMarkerName
	project := func(files tree) tree {
		out := make(tree, len(files))
		for k, e := range files {
			if e.Directory {
				k += suffix
			}
			out[k] = e
		}
		return out
	}
	names := make(nameIndex)
	for _, snap := range []tree{r.Base, r.Local, r.Remote} {
		for k, e := range snap {
			if err := names.add(k, e.Directory); err != nil {
				return ThreeWayPlan{Operations: []PlannedChange{}, Conflicts: []PlanConflict{{Path: k, Kind: "file_directory"}}}, nil
			}
		}
	}
	plan, err := BuildSyncPlanCPP(ctx, exe, ThreeWayRequest{Base: project(r.Base), Local: project(r.Local), Remote: project(r.Remote)})
	if err != nil {
		return ThreeWayPlan{}, err
	}
	for i, op := range plan.Operations {
		plan.Operations[i].Path = strings.TrimSuffix(op.Path, suffix)
	}
	for i, c := range plan.Conflicts {
		plan.Conflicts[i].Path = strings.TrimSuffix(c.Path, suffix)
	}
	return plan, nil
}

func emptyDirectory(root *os.Root, name string) error {
	info, err := root.Lstat(name)
	if err != nil {
		return err
	}
	if !info.IsDir() || link(info) {
		return ErrPath
	}
	files, err := fs.ReadDir(root.FS(), filepath.ToSlash(name))
	if err != nil {
		return err
	}
	if len(files) != 0 {
		return ErrStalePlan
	}
	return nil
}
