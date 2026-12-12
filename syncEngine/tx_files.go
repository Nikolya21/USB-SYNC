package syncEngine

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const workDir = ".tmp-usb-sync-txn"

func validPath(path string) bool {
	if len(path) > math.MaxUint16 || !fs.ValidPath(path) || path == "." || !filepath.IsLocal(filepath.FromSlash(path)) ||
		strings.ContainsAny(path, "\\:<>\"|?*") || strings.IndexFunc(path, func(r rune) bool { return r < 32 }) >= 0 {
		return false
	}
	for part := range strings.SplitSeq(path, "/") {
		lower := strings.ToLower(part)
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || lower == workDir ||
			lower == ManifestFileName || lower == FolderMarkerName {
			return false
		}
		stem, _, _ := strings.Cut(lower, ".")
		switch strings.TrimRight(stem, " ") {
		case "con", "prn", "aux", "nul", "conin$", "conout$":
			return false
		}
		if len(stem) == 4 && (strings.HasPrefix(stem, "com") || strings.HasPrefix(stem, "lpt")) && stem[3] >= '1' && stem[3] <= '9' {
			return false
		}
	}
	return true
}

func pending(dir string) error {
	path := filepath.Join(dir, workDir)
	_, err := os.Lstat(path)
	if err == nil {
		return fmt.Errorf("%w (%s)", ErrRecovery, path)
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Verify the roots before linking, transferring or inspecting a journal.
func checkRoots(local, usb string, recovering bool) error {
	canonical := make([]string, 2)
	for i, dir := range []string{local, usb} {
		if !filepath.IsAbs(dir) {
			return ErrPath
		}
		info, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !info.IsDir() || link(info) {
			return fmt.Errorf("%w: %s", ErrPath, dir)
		}
		full, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		canonical[i] = strings.ToUpper(filepath.Clean(full))
		if err := pending(dir); err != nil && !recovering {
			return err
		}
	}
	if below(canonical[0], canonical[1]) || below(canonical[1], canonical[0]) {
		return fmt.Errorf("%w: рабочая папка и USB пересекаются", ErrPath)
	}
	return nil
}

func below(parent, path string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && filepath.IsLocal(rel)
}

// digest streams files, optionally into an exclusively created staging file.
func digest(ctx context.Context, r *os.Root, name string, dst io.Writer, buf []byte) (entry, error) {
	var e entry
	info, err := r.Lstat(name)
	if err != nil {
		return e, err
	}
	if !info.Mode().IsRegular() || link(info) {
		return e, fmt.Errorf("%w: %s", ErrPath, name)
	}
	f, err := r.Open(name)
	if err != nil {
		return e, err
	}
	defer f.Close()
	h := sha256.New()
	writer := io.Writer(h)
	if dst != nil {
		writer = io.MultiWriter(dst, h)
	}
	for {
		if err := ctx.Err(); err != nil {
			return e, err
		}
		n, readErr := f.Read(buf)
		if n > 0 {
			if _, err := writer.Write(buf[:n]); err != nil {
				return e, err
			}
			e.Size += int64(n)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return e, readErr
		}
	}
	after, err := f.Stat()
	if err != nil {
		return e, err
	}
	if !os.SameFile(info, after) || after.Size() != e.Size || info.Size() != e.Size || !info.ModTime().Equal(after.ModTime()) {
		return e, fmt.Errorf("%w: %s", ErrStalePlan, name)
	}
	copy(e.ContentHash[:], h.Sum(nil))
	return e, nil
}

func verifyFile(ctx context.Context, r *os.Root, name string, want entry, buf []byte) error {
	if want.Directory {
		return emptyDirectory(r, name)
	}
	got, err := digest(ctx, r, name, nil, buf)
	if err != nil {
		return err
	}
	if !same(got, want) {
		return fmt.Errorf("%w: %s", ErrStalePlan, name)
	}
	return nil
}

// No mtime cache here. A missing, extra or unreadable file invalidates the plan.
func (v *volume) verify(ctx context.Context, want tree, buf []byte) error {
	seen := make(nameIndex)
	for path, e := range want {
		if err := seen.add(path, e.Directory); err != nil {
			return err
		}
	}
	count := 0
	err := fs.WalkDir(v.root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if link(info) {
			return fmt.Errorf("%w: %q", ErrPath, path)
		}
		if path == workDir && v.owned != nil {
			// Compare two handle-based stat results, including on Windows.
			current, err := v.root.Lstat(workDir)
			if err != nil {
				return err
			}
			if !os.SameFile(v.owned, current) {
				return ErrRecovery
			}
			return fs.SkipDir
		}
		if path == v.service && info.Mode().IsRegular() {
			return nil
		}
		_, implied := seen[strings.ToUpper(path)]
		if err := seen.add(path, d.IsDir()); err != nil {
			return err
		}
		if d.IsDir() {
			if e, ok := want[path]; ok && e.Directory {
				count++
			} else if !implied {
				return fmt.Errorf("%w: %s", ErrStalePlan, path)
			}
			return nil
		}
		e, ok := want[path]
		if !ok {
			return fmt.Errorf("%w: %s", ErrStalePlan, path)
		}
		count++
		return verifyFile(ctx, v.root, filepath.FromSlash(path), e, buf)
	})
	if err != nil {
		return err
	}
	if count != len(want) {
		return fmt.Errorf("%w: %s", ErrStalePlan, v.root.Name())
	}
	return nil
}
