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
	"strconv"
	"strings"
)

const (
	staging  = "staging"
	changing = "changing"
	finished = "finished"
)

// The authority for recovery is kept only in the per-PC, per-vault state.
// In particular, paths from a journal on the USB drive are never executed.
type intent struct {
	ID      string
	Publish bool
	Phase   string
	Files   [3][]*change
}

func (in intent) persist(state *volume) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return writeBytesAtomic(filepath.Join(state.root.Name(), workDir, "intent.json"), data)
}

func (v *volume) claim(id string) error {
	if err := v.reserve(); err != nil {
		return err
	}
	return v.writeNew(filepath.Join(workDir, "owner"), func(f *os.File) error {
		_, err := f.WriteString(id)
		return err
	})
}

func (paths Paths) CanRecover() bool {
	info, err := os.Lstat(filepath.Join(filepath.Dir(paths.Base), workDir, "intent.json"))
	return err == nil && info.Mode().IsRegular() && !link(info)
}

func (v *volume) attach() error {
	info, err := v.root.Lstat(workDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || link(info) {
		return ErrPath
	}
	v.owned = info
	return nil
}

func (v *volume) checkWorkFiles(in intent) error {
	if v.owned == nil {
		return nil
	}
	list, err := fs.ReadDir(v.root.FS(), workDir)
	if err != nil {
		return err
	}
	if !v.isState && len(list) > 0 {
		token, err := v.root.ReadFile(filepath.Join(workDir, "owner"))
		if err != nil || string(token) != in.ID {
			return ErrRecovery
		}
	}
	allowed := map[string]bool{"journal.json": true}
	if v.isState {
		allowed["intent.json"] = true
	} else {
		allowed["owner"] = true
	}
	for _, op := range v.changes {
		allowed[filepath.Base(op.staged())] = op.After != ""
		allowed[filepath.Base(op.backup())] = op.Before != ""
	}
	for _, file := range list {
		name := file.Name()
		info, err := file.Info()
		if err != nil {
			return err
		}
		if info.IsDir() && !link(info) && (strings.HasPrefix(name, "new-") || strings.HasPrefix(name, "old-")) {
			if err := emptyDirectory(v.root, filepath.Join(workDir, name)); err != nil {
				return err
			}
		} else if !info.Mode().IsRegular() || link(info) {
			return ErrPath
		}
		if allowed[name] {
			continue
		}
		// While staging no live file can have been moved. A power loss can
		// leave a partial new-N or an unfinished manifest write.
		if suffix, ok := strings.CutPrefix(name, "new-"); ok && in.Phase == staging {
			if _, err := strconv.ParseUint(suffix, 10, 32); err == nil {
				v.extra = append(v.extra, filepath.Join(workDir, name))
				continue
			}
		}
		if strings.HasPrefix(name, ".tmp-manifest-") {
			v.extra = append(v.extra, filepath.Join(workDir, name))
			continue
		}
		return fmt.Errorf("%w: %s", ErrRecovery, name)
	}
	return nil
}

func (v *volume) fingerprint(ctx context.Context, name string, buf []byte) (entry, string, error) {
	info, err := v.root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return entry{}, "", nil
	}
	if err != nil {
		return entry{}, "", err
	}
	if info.IsDir() && !link(info) {
		return directory(name), hex.EncodeToString(directoryHash[:]), nil
	}
	if !info.Mode().IsRegular() || link(info) {
		return entry{}, "", ErrPath
	}
	e, err := digest(ctx, v.root, name, nil, buf)
	if err != nil {
		return entry{}, "", err
	}
	return e, hex.EncodeToString(e.ContentHash[:]), nil
}

// Infer progress from the three possible file locations. A changed destination
// or a missing original that should still exist prevents any automatic write.
func (v *volume) inspectChange(ctx context.Context, op *change, committed bool, buf []byte) error {
	path := filepath.FromSlash(op.Path)
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		info, err := v.root.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil || !info.IsDir() || link(info) {
			return ErrPath
		}
	}
	current, live, err := v.fingerprint(ctx, path, buf)
	if err != nil {
		return err
	}
	old, backup, err := v.fingerprint(ctx, op.backup(), buf)
	if err != nil {
		return err
	}
	_, next, err := v.fingerprint(ctx, op.staged(), buf)
	if err != nil {
		return err
	}
	if backup != "" && old.Directory != op.Directory || live != "" && current.Directory != op.Directory {
		return ErrRecovery
	}
	if backup != "" && backup != op.Before || next != "" && next != op.After {
		return ErrRecovery
	}
	if committed {
		if live != op.After || next != "" {
			return ErrRecovery
		}
		return nil
	}
	if backup == "" && live == op.Before {
		return nil
	}
	if op.Before != "" && backup == "" {
		return ErrRecovery
	}
	if live != "" && (live != op.After || next != "") {
		return ErrRecovery
	}
	op.old, op.next = old, current
	op.moved, op.installed = backup != "", live != ""
	return nil
}

func validateChanges(v *volume, role int, ops []*change) error {
	names := make(nameIndex)
	seen := map[string]bool{}
	for i, op := range ops {
		if op == nil || op.Slot != i || seen[op.Path] || op.Before == "" && op.After == "" {
			return ErrRecovery
		}
		for _, hash := range []string{op.Before, op.After} {
			if hash != "" {
				if _, err := hex.DecodeString(hash); err != nil || len(hash) != 64 {
					return ErrRecovery
				}
			}
		}
		seen[op.Path] = true
		if role == 2 {
			if op.Path != v.service || len(ops) != 1 {
				return ErrRecovery
			}
		} else if role == 1 && op.Path == v.service {
			if i != len(ops)-1 {
				return ErrRecovery
			}
		} else if err := names.add(op.Path, op.Directory); err != nil {
			return err
		}
	}
	v.changes = ops
	return nil
}

// Recover either rolls back a partially applied plan, or finishes cleanup of
// an already verified publication. It can be retried after another interruption.
func Recover(ctx context.Context, paths Paths, guard Guard) (err error) {
	defer func() {
		if err != nil && !errors.Is(err, ErrRecovery) {
			err = errors.Join(ErrRecovery, err)
		}
	}()
	check := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if guard != nil {
			return guard()
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	if err := paths.validate(true); err != nil {
		return err
	}
	vols := []*volume{{service: FolderMarkerName}, {service: ManifestFileName}, {service: filepath.Base(paths.Base), isState: true}}
	for i, dir := range []string{paths.Local, paths.USB, filepath.Dir(paths.Base)} {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		defer root.Close()
		vols[i].root = root
		if err := vols[i].attach(); err != nil {
			return err
		}
	}
	state := vols[2]
	if state.owned == nil || !paths.CanRecover() {
		return ErrRecovery
	}
	data, err := state.root.ReadFile(filepath.Join(workDir, "intent.json"))
	if err != nil {
		return err
	}
	var in intent
	if json.Unmarshal(data, &in) != nil || len(in.ID) < 16 || (in.Phase != staging && in.Phase != changing && in.Phase != finished) {
		return ErrRecovery
	}
	if !in.Publish && (vols[1].owned != nil || len(in.Files[1]) != 0) {
		return ErrRecovery
	}
	if in.Phase != staging && len(in.Files[2]) != 1 {
		return ErrRecovery
	}
	buf := make([]byte, 128*1024)
	for i, v := range vols {
		if in.Phase == staging && len(in.Files[i]) != 0 {
			return ErrRecovery
		}
		if err := validateChanges(v, i, in.Files[i]); err != nil {
			return err
		}
		if err := v.checkWorkFiles(in); err != nil {
			return err
		}
		for _, op := range v.changes {
			if err := v.inspectChange(ctx, op, in.Phase == finished, buf); err != nil {
				return fmt.Errorf("%w: %s", err, op.Path)
			}
		}
	}
	if err := check(); err != nil {
		return err
	}
	if in.Phase == changing {
		for i := len(vols) - 1; i >= 0; i-- {
			if err := vols[i].rollback(buf); err != nil {
				return err
			}
		}
	}
	if err := check(); err != nil {
		return err
	}
	for _, v := range vols {
		if err := v.cleanup(); err != nil {
			return err
		}
	}
	return nil
}
