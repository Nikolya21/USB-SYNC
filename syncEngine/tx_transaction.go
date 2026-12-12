package syncEngine

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Each destination stages its own files. All renames stay on that volume.
// The journal is written before the first change to any working tree.
// Never replay a journal supplied on a removable device as trusted commands.
type volume struct {
	isState bool
	extra   []string
	root    *os.Root
	service string
	owned   fs.FileInfo
	changes []*change
	dirs    []string
}

type change struct {
	Directory        bool   `json:"directory,omitempty"`
	Path             string `json:"path"`
	Slot             int    `json:"slot"`
	Before           string `json:"before_sha256,omitempty"`
	After            string `json:"after_sha256,omitempty"`
	old, next        entry
	moved, installed bool
}

func (op *change) staged() string { return filepath.Join(workDir, fmt.Sprintf("new-%d", op.Slot)) }
func (op *change) backup() string { return filepath.Join(workDir, fmt.Sprintf("old-%d", op.Slot)) }

func (v *volume) reserve() error {
	if err := v.root.Mkdir(workDir, 0700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return ErrRecovery
		}
		return err
	}
	info, err := v.root.Lstat(workDir)
	if err != nil {
		return err
	}
	if !info.IsDir() || link(info) {
		return ErrPath
	}
	v.owned = info
	return nil
}

func (v *volume) add(path string, before *entry) *change {
	op := &change{Path: path, Slot: len(v.changes)}
	if before != nil {
		op.old = *before
		op.Directory = before.Directory
		op.Before = hex.EncodeToString(before.ContentHash[:])
	}
	v.changes = append(v.changes, op)
	return op
}

func (op *change) setNext(e entry) {
	op.next = e
	op.Directory = e.Directory
	op.After = hex.EncodeToString(e.ContentHash[:])
}

func (v *volume) writeNew(name string, write func(*os.File) error) error {
	f, err := v.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	return errors.Join(err, f.Close())
}

func (v *volume) stageFile(ctx context.Context, src *volume, path string, before tree, after tree, buf []byte) error {
	old, had := before[path]
	target, copyFile := after[path]
	if !had && !copyFile {
		return nil
	} // logical deletion on a metadata-only drive
	var prev *entry
	if had {
		prev = &old
	}
	op := v.add(path, prev)
	if !copyFile {
		return nil
	}
	op.setNext(target)
	if target.Directory {
		return v.root.Mkdir(op.staged(), 0700)
	}
	if err := v.writeNew(op.staged(), func(f *os.File) error {
		got, err := digest(ctx, src.root, filepath.FromSlash(path), f, buf)
		if err != nil {
			return err
		}
		if !same(got, target) {
			return fmt.Errorf("%w: %s", ErrStalePlan, path)
		}
		return nil
	}); err != nil {
		return err
	}
	return verifyFile(ctx, v.root, op.staged(), target, buf)
}

// The old manifest remains live until all user data has been verified.
func (v *volume) stageManifest(ctx context.Context, m *Manifest, buf []byte) error {
	old, err := digest(ctx, v.root, v.service, nil, buf)
	if err != nil {
		return err
	}
	op := v.add(v.service, &old)
	path := filepath.Join(v.root.Name(), op.staged())
	if err := SaveManifest(path, m); err != nil {
		return err
	}
	if err := checkManifest(path, m); err != nil {
		return err
	}
	next, err := digest(ctx, v.root, op.staged(), nil, buf)
	if err == nil {
		op.setNext(next)
	}
	return err
}

func (v *volume) journal(id string, rev uint32) error {
	if v.owned == nil {
		return nil
	}
	return v.writeNew(filepath.Join(workDir, "journal.json"), func(f *os.File) error {
		return json.NewEncoder(f).Encode(struct {
			ID             string
			TargetRevision uint32
			Changes        []*change
		}{id, rev, v.changes})
	})
}

func (v *volume) parents(dir string) error {
	if dir == "." {
		return nil
	}
	info, err := v.root.Lstat(dir)
	if err == nil {
		if !info.IsDir() || link(info) {
			return fmt.Errorf("%w: %s", ErrPath, dir)
		}
		return nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := v.parents(filepath.Dir(dir)); err != nil {
		return err
	}
	if err := v.root.Mkdir(dir, 0700); err != nil {
		return err
	}
	v.dirs = append(v.dirs, dir)
	return nil
}

func absent(root *os.Root, path string) error {
	_, err := root.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", ErrStalePlan, path)
}

func (v *volume) install(ctx context.Context, op *change, buf []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dst := filepath.FromSlash(op.Path)
	if op.Before != "" {
		if err := verifyFile(ctx, v.root, dst, op.old, buf); err != nil {
			return err
		}
		if err := absent(v.root, op.backup()); err != nil {
			return err
		}
		if err := v.root.Rename(dst, op.backup()); err != nil {
			return err
		}
		op.moved = true
		if err := verifyFile(ctx, v.root, op.backup(), op.old, buf); err != nil {
			return err
		}
	}
	if op.After == "" {
		return nil
	}
	if err := v.parents(filepath.Dir(dst)); err != nil {
		return err
	}
	if err := absent(v.root, dst); err != nil {
		return err
	}
	if err := v.root.Rename(op.staged(), dst); err != nil {
		return err
	}
	op.installed = true
	return nil
}

// Undo only our own writes, in reverse order. A newer edit must survive.
func (v *volume) rollback(buf []byte) error {
	ctx := context.Background()
	for i := len(v.changes) - 1; i >= 0; i-- {
		op := v.changes[i]
		dst := filepath.FromSlash(op.Path)
		if op.installed {
			if err := verifyFile(ctx, v.root, dst, op.next, buf); err != nil {
				return err
			}
			if err := absent(v.root, op.staged()); err != nil {
				return err
			}
			if err := v.root.Rename(dst, op.staged()); err != nil {
				return err
			}
		}
		if op.moved {
			if err := absent(v.root, dst); err != nil {
				return err
			}
			if err := verifyFile(ctx, v.root, op.backup(), op.old, buf); err != nil {
				return err
			}
			if err := v.root.Rename(op.backup(), dst); err != nil {
				return err
			}
		}
	}
	for i := len(v.dirs) - 1; i >= 0; i-- {
		if err := v.root.Remove(v.dirs[i]); err != nil {
			return err
		}
	}
	return nil
}

// Remove only known temporary names. Never recursively delete an unfamiliar directory.
func (v *volume) cleanup() error {
	if v.owned == nil {
		return nil
	}
	now, err := v.root.Lstat(workDir)
	if err != nil {
		return err
	}
	if !os.SameFile(now, v.owned) {
		return ErrRecovery
	}
	remove := func(path string) error {
		err := v.root.Remove(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, op := range v.changes {
		if err := remove(op.staged()); err != nil {
			return err
		}
		if err := remove(op.backup()); err != nil {
			return err
		}
	}
	if err := remove(filepath.Join(workDir, "journal.json")); err != nil {
		return err
	}
	for _, tmp := range v.extra {
		if err := remove(tmp); err != nil {
			return err
		}
	}
	token := "owner"
	if v.isState {
		token = "intent.json"
	}
	if err := remove(filepath.Join(workDir, token)); err != nil {
		return err
	}
	return v.root.Remove(workDir)
}
