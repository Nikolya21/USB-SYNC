package syncEngine

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Result struct {
	SyncStats
	Revision   uint32 `json:"revision"`
	Operations int    `json:"operations"`
	Bytes      int64  `json:"bytes"`
	Warning    string `json:"warning,omitempty"`
}

// Guard rechecks the application-specific USB identity and local folder marker.
// Its failure aborts the transaction, including during commit.
type Guard func() error

func checkManifest(path string, want *Manifest) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || link(info) {
		return ErrPath
	}
	got, err := LoadBaseManifest(path)
	if err != nil {
		return err
	}
	if !maps.Equal(got.Entries, want.Entries) {
		inferParents(got.Entries)
	}
	if got.Revision != want.Revision || got.MetadataOnly != want.MetadataOnly ||
		got.ScanTimeUnix != want.ScanTimeUnix || !maps.Equal(got.Entries, want.Entries) {
		return fmt.Errorf("%w: %s", ErrStalePlan, path)
	}
	return nil
}

// A first link may have no per-computer state directory yet.
func resolveParent(path string) (string, error) {
	for {
		full, err := filepath.EvalSymlinks(path)
		if !os.IsNotExist(err) || filepath.Dir(path) == path {
			return full, err
		}
		path = filepath.Dir(path)
	}
}

// Check the transaction markers even for a preview or a no-op.
func (paths Paths) Check() error {
	return paths.validate(false)
}

func (paths Paths) validate(recovering bool) error {
	if err := checkRoots(paths.Local, paths.USB, recovering); err != nil {
		return err
	}
	if !filepath.IsAbs(paths.Base) {
		return ErrPath
	}
	dir := filepath.Dir(paths.Base)
	if err := pending(dir); err != nil && !recovering {
		return err
	}
	full, err := resolveParent(dir)
	if err != nil {
		return err
	}
	for _, root := range []string{paths.Local, paths.USB} {
		canonical, err := filepath.EvalSymlinks(root)
		if err != nil {
			return err
		}
		if below(strings.ToUpper(canonical), strings.ToUpper(full)) {
			return ErrPath
		}
	}
	return nil
}

// Apply consumes only the snapshots retained by Go. The UI supplies neither
// file paths nor operations. A nonempty Warning means commit succeeded but
// housekeeping failed, so repeating the transfer would be misleading.
func Apply(ctx context.Context, paths Paths, p *PreparedSync, confirmed bool, guard Guard) (res Result, err error) {
	summary, err := Describe(p)
	if err != nil {
		return res, err
	}
	if summary.Deletes > 0 && !confirmed {
		return res, ErrConfirm
	}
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
		return res, err
	}
	if err := paths.Check(); err != nil {
		return res, err
	}
	remotePath := filepath.Join(paths.USB, ManifestFileName)
	checkInputs := func() error {
		if err := check(); err != nil {
			return err
		}
		if err := checkManifest(paths.Base, p.Base); err != nil {
			return errors.Join(ErrStalePlan, err)
		}
		if err := checkManifest(remotePath, p.Remote); err != nil {
			return errors.Join(ErrStalePlan, err)
		}
		return nil
	}
	if err := checkInputs(); err != nil {
		return res, err
	}

	local := &volume{service: FolderMarkerName}
	usb := &volume{service: ManifestFileName}
	state := &volume{service: filepath.Base(paths.Base), isState: true}
	volumes := []*volume{local, usb, state}
	for i, dir := range []string{paths.Local, paths.USB, filepath.Dir(paths.Base)} {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return res, err
		}
		defer root.Close()
		volumes[i].root = root
	}
	buf := make([]byte, 128*1024)
	physical := physicalFiles(p)
	verifyInputs := func() error {
		if err := local.verify(ctx, p.Local.Entries, buf); err != nil {
			return err
		}
		if err := usb.verify(ctx, physical, buf); err != nil {
			return err
		}
		return checkInputs()
	}
	if !summary.UpdateBase {
		if err := verifyInputs(); err != nil {
			return res, err
		}
		return Result{Revision: p.Remote.Revision}, nil
	}

	if err := checkSpace(paths, summary, p.Target, availableBytes); err != nil {
		return res, err
	}
	committed := false
	defer func() {
		// On a panic leave the journal and backups intact.
		if !committed && err == nil {
			return
		}
		if err != nil {
			// Preserve all journals if restoration is incomplete, including
			// those on still accessible volumes after a USB disconnect.
			var undo error
			for i := len(volumes) - 1; i >= 0; i-- {
				undo = errors.Join(undo, volumes[i].rollback(buf))
			}
			if undo != nil {
				err = errors.Join(err, ErrRecovery, undo)
				return
			}
		}
		var cleanup error
		for _, v := range volumes {
			if cleanup = v.cleanup(); cleanup != nil {
				break
			}
		}
		if cleanup != nil {
			if err == nil {
				res.Warning = fmt.Sprintf("Файлы синхронизированы. Проверьте остатки %s. %v", workDir, cleanup)
			} else {
				err = errors.Join(err, ErrRecovery, cleanup)
			}
		}
	}()
	// Save the transaction identity in the computer's own state before
	// touching either workspace. Only this record may drive recovery.
	id := rand.Text()
	if err := state.reserve(); err != nil {
		return res, err
	}
	record := intent{ID: id, Publish: summary.Publish, Phase: staging}
	if err := record.persist(state); err != nil {
		return res, err
	}
	if err := local.claim(id); err != nil {
		return res, err
	}
	if summary.Publish {
		if err := usb.claim(id); err != nil {
			return res, err
		}
	}

	// Stage both directions and both new manifests before touching originals.
	for _, op := range summary.Operations {
		dst, src, prior := usb, local, physical
		if op.Action == Download || op.Action == DeleteLocal {
			dst, src, prior = local, usb, p.Local.Entries
		}
		if err := dst.stageFile(ctx, src, op.Path, prior, p.Target, buf); err != nil {
			return res, fmt.Errorf("подготовка %s: %w", op.Path, err)
		}
	}
	target := &Manifest{Entries: p.Target, Revision: p.Remote.Revision, ScanTimeUnix: time.Now().UnixNano()}
	if summary.Publish {
		target.Revision++
		if err := usb.stageManifest(ctx, target, buf); err != nil {
			return res, err
		}
	}
	if err := state.stageManifest(ctx, target, buf); err != nil {
		return res, err
	}
	for _, v := range volumes {
		if err := v.journal(id, target.Revision); err != nil {
			return res, err
		}
	}
	if err := verifyInputs(); err != nil {
		return res, errors.Join(ErrStalePlan, err)
	}

	record.Phase = changing
	record.Files = [3][]*change{local.changes, usb.changes, state.changes}
	if err := record.persist(state); err != nil {
		return res, err
	}
	if err := check(); err != nil {
		return res, err
	}
	for _, v := range []*volume{local, usb} {
		for _, op := range v.changes {
			if op.Path == v.service {
				continue
			}
			if err := v.install(ctx, op, buf); err != nil {
				return res, fmt.Errorf("применение %s: %w", op.Path, err)
			}
		}
	}
	if err := local.verify(ctx, p.Target, buf); err != nil {
		return res, err
	}
	if err := usb.verify(ctx, p.Target, buf); err != nil {
		return res, err
	}
	if err := checkInputs(); err != nil {
		return res, err
	}

	// Only the USB publication increments the revision. The local base is
	// the final commit step even on a mixed upload/download.
	remote := p.Remote
	if summary.Publish {
		if err := usb.install(ctx, usb.changes[len(usb.changes)-1], buf); err != nil {
			return res, err
		}
		remote = target
	}
	if err := checkManifest(remotePath, remote); err != nil {
		return res, err
	}
	if err := check(); err != nil {
		return res, err
	}
	if err := state.install(ctx, state.changes[0], buf); err != nil {
		return res, err
	}
	if err := checkManifest(paths.Base, target); err != nil {
		return res, err
	}
	// The removable device may disappear while the local base is written.
	// Keep all backups until both manifests and the device have been checked.
	if err := check(); err != nil {
		return res, err
	}
	if err := checkManifest(remotePath, remote); err != nil {
		return res, err
	}
	record.Phase = finished
	if err := record.persist(state); err != nil {
		return res, err
	}
	committed = true
	return Result{SyncStats: summary.stats(p), Operations: len(summary.Operations), Revision: target.Revision, Bytes: summary.Bytes}, nil
}

// Inspect is read-only. In particular a zero-operation plan must not announce
// equality when bytes disappeared from a nominally complete USB copy.
func Inspect(ctx context.Context, paths Paths, p *PreparedSync) (Summary, error) {
	summary, err := Describe(p)
	if err != nil {
		return Summary{}, err
	}
	if err := paths.Check(); err != nil {
		return Summary{}, err
	}
	if err := checkManifest(paths.Base, p.Base); err != nil {
		return Summary{}, err
	}
	if err := checkManifest(filepath.Join(paths.USB, ManifestFileName), p.Remote); err != nil {
		return Summary{}, err
	}
	buf := make([]byte, 128*1024)
	for _, side := range []struct {
		path, service string
		expected      tree
	}{{paths.USB, ManifestFileName, physicalFiles(p)}, {paths.Local, FolderMarkerName, p.Local.Entries}} {
		r, err := os.OpenRoot(side.path)
		if err != nil {
			return Summary{}, err
		}
		v := volume{root: r, service: side.service}
		err = v.verify(ctx, side.expected, buf)
		r.Close()
		if err != nil {
			return Summary{}, err
		}
	}
	return summary, nil
}

func physicalFiles(p *PreparedSync) tree {
	if p.Remote.MetadataOnly {
		return tree{}
	}
	return p.Remote.Entries
}
