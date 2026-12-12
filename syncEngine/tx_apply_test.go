package syncEngine

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func put(t *testing.T, dir, path, data string) {
	t.Helper()
	f := filepath.Join(dir, path)
	must(t, os.MkdirAll(filepath.Dir(f), 0700))
	must(t, os.WriteFile(f, []byte(data), 0600))
}
func read(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	must(t, err)
	return string(b)
}
func expect(t *testing.T, dir, path, data string) {
	t.Helper()
	if got := read(t, filepath.Join(dir, path)); got != data {
		t.Errorf("%s: %q, want %q", path, got, data)
	}
}
func noFile(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected absence %s: %v", path, err)
	}
}
func clean(t *testing.T, p Paths) {
	t.Helper()
	for _, root := range []string{p.Local, p.USB, filepath.Dir(p.Base)} {
		noFile(t, filepath.Join(root, workDir))
	}
}
func paths(t *testing.T) Paths {
	return Paths{t.TempDir(), t.TempDir(), filepath.Join(t.TempDir(), "base.bin")}
}
func manifest(t *testing.T, dir string, revision uint32) *Manifest {
	t.Helper()
	files, err := scanWorkspace(t.Context(), dir)
	must(t, err)
	return &Manifest{Entries: files, Revision: revision}
}
func cli(t *testing.T, p Paths) *PreparedSync {
	t.Helper()
	exe := os.Getenv("SYNC_CORE_EXE")
	if exe == "" {
		t.Skip("set SYNC_CORE_EXE for the real C++ planner")
	}
	prepared, err := PrepareSync(t.Context(), p.Local, p.USB, p.Base, exe)
	must(t, err)
	return prepared
}
func execute(t *testing.T, p Paths, prep *PreparedSync, want uint32) {
	t.Helper()
	res, err := Apply(t.Context(), p, prep, true, nil)
	must(t, err)
	if res.Revision != want || res.Warning != "" {
		t.Fatalf("unexpected result %+v", res)
	}
	clean(t, p)
}

func TestRealPlannerThreeComputers(t *testing.T) {
	c1, c2, c3 := paths(t), paths(t), paths(t)
	c2.USB, c3.USB = c1.USB, c1.USB
	for _, p := range []Paths{c1, c2, c3} {
		put(t, p.Local, "a.txt", "A0")
		put(t, p.Local, "b.txt", "B0")
		put(t, p.Local, "папка/пустой", "")
		put(t, p.Local, FolderMarkerName, "marker")
		must(t, InitializeBaseManifest(t.Context(), p.Local, p.USB, p.Base))
	}
	seed := cli(t, c1)
	if len(seed.Plan.Operations) != 0 {
		t.Fatal("C++ should see no logical change")
	}
	info, err := Describe(seed)
	must(t, err)
	if len(info.Operations) != 4 || info.Bytes != 4 || !info.Publish {
		t.Fatalf("incomplete preview %+v", info)
	}
	execute(t, c1, seed, 2)
	expect(t, c1.USB, "папка/пустой", "")
	noFile(t, filepath.Join(c1.USB, FolderMarkerName))

	put(t, c1.Local, "a.txt", "A1")
	put(t, c2.Local, "b.txt", "B1")
	execute(t, c1, cli(t, c1), 3)
	mixedPlan := cli(t, c2)
	if len(mixedPlan.Plan.Operations) != 2 {
		t.Fatal(mixedPlan.Plan)
	}
	execute(t, c2, mixedPlan, 4)
	head := filepath.Join(c1.USB, ManifestFileName)
	published := read(t, head)
	for _, p := range []Paths{c1, c3, c2} {
		execute(t, p, cli(t, p), 4)
		expect(t, p.Local, "a.txt", "A1")
		expect(t, p.Local, "b.txt", "B1")
		expect(t, p.Local, FolderMarkerName, "marker")
		if read(t, head) != published {
			t.Fatal("pull or no-op changed USB")
		}
		before := read(t, p.Base)
		execute(t, p, cli(t, p), 4)
		if read(t, p.Base) != before {
			t.Fatal("repeated no-op updated base")
		}
	}
	put(t, c1.Local, "a.txt", "from C1")
	put(t, c2.Local, "a.txt", "from C2")
	execute(t, c1, cli(t, c1), 5)
	if _, err := Apply(t.Context(), c2, cli(t, c2), true, nil); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	expect(t, c2.Local, "a.txt", "from C2")
	expect(t, c2.USB, "a.txt", "from C1")
}

// Deterministic fixture exercising the Go executor even without the CLI.
func mixed(t *testing.T) (Paths, *PreparedSync) {
	p := paths(t)
	for _, dir := range []string{p.Local, p.USB} {
		for _, name := range []string{"a", "b", "goneA", "goneB"} {
			put(t, dir, name, "old")
		}
	}
	base := manifest(t, p.Local, 7)
	must(t, SaveBaseManifest(p.Base, base))
	put(t, p.Local, "a", "new")
	put(t, p.USB, "b", "new")
	put(t, p.Local, "docs/new.txt", "other")
	must(t, os.Remove(filepath.Join(p.Local, "goneA")))
	must(t, os.Remove(filepath.Join(p.USB, "goneB")))
	local, remote := manifest(t, p.Local, 0), manifest(t, p.USB, 8)
	must(t, SaveManifest(filepath.Join(p.USB, ManifestFileName), remote))
	plan := ThreeWayPlan{Operations: []PlannedChange{
		{Action: Upload, Path: "a"}, {Action: Download, Path: "b"},
		{Action: Upload, Path: "docs"}, {Action: Upload, Path: "docs/new.txt"},
		{Action: DeleteRemote, Path: "goneA"}, {Action: DeleteLocal, Path: "goneB"},
	}}
	return p, &PreparedSync{Base: base, Local: local, Remote: remote, Plan: plan,
		Target: tree{"a": local.Entries["a"], "b": remote.Entries["b"], "docs": local.Entries["docs"], "docs/new.txt": local.Entries["docs/new.txt"]}}
}
func TestMixedAndConfirmation(t *testing.T) {
	p, plan := mixed(t)
	if _, err := Apply(t.Context(), p, plan, false, nil); !errors.Is(err, ErrConfirm) {
		t.Fatal(err)
	}
	clean(t, p)
	expect(t, p.Local, "goneB", "old")
	expect(t, p.USB, "goneA", "old")
	execute(t, p, plan, 9)
	for _, dir := range []string{p.Local, p.USB} {
		expect(t, dir, "a", "new")
		expect(t, dir, "b", "new")
		expect(t, dir, "docs/new.txt", "other")
		noFile(t, filepath.Join(dir, "goneA"))
		noFile(t, filepath.Join(dir, "goneB"))
	}
	if _, err := Apply(t.Context(), p, plan, true, nil); !errors.Is(err, ErrStalePlan) {
		t.Fatal(err)
	}
}
func TestCancellationAndStaleInputs(t *testing.T) {
	for _, mode := range []string{"cancel", "local", "usb", "missing", "extra", "base", "manifest", "link", "hidden", "pending", "case"} {
		t.Run(mode, func(t *testing.T) {
			p, plan := mixed(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			head := filepath.Join(p.USB, ManifestFileName)
			switch mode {
			case "cancel":
				cancel()
			case "local":
				name := filepath.Join(p.Local, "a")
				st, err := os.Stat(name)
				must(t, err)
				put(t, p.Local, "a", "BAD")
				must(t, os.Chtimes(name, time.Now(), st.ModTime()))
			case "usb":
				put(t, p.USB, "goneA", "BAD")
			case "missing":
				must(t, os.Remove(filepath.Join(p.USB, "b")))
			case "extra":
				put(t, p.Local, "late", "extra")
			case "base":
				put(t, filepath.Dir(p.Base), filepath.Base(p.Base), "broken")
			case "manifest":
				planCopy := *plan.Remote
				planCopy.Revision++
				must(t, SaveManifest(head, &planCopy))
			case "link":
				if err := os.Symlink(t.TempDir(), filepath.Join(p.Local, "link")); err != nil {
					t.Skip(err)
				}
			case "hidden":
				put(t, p.Local, ".tmp-user", "do not lose")
			case "pending":
				put(t, p.USB, workDir+"/journal.json", "interrupted")
			case "case":
				must(t, os.Mkdir(filepath.Join(p.USB, "DOCS"), 0700))
			}
			before, base := read(t, head), read(t, p.Base)
			if _, err := Apply(ctx, p, plan, true, nil); err == nil {
				t.Fatal("unsafe execution")
			}
			if before != read(t, head) || base != read(t, p.Base) {
				t.Fatal("metadata changed")
			}
			expect(t, p.Local, "goneB", "old")
			expect(t, p.USB, "a", "old")
			if mode == "pending" {
				expect(t, p.USB, workDir+"/journal.json", "interrupted")
			} else {
				clean(t, p)
			}
		})
	}
}

func TestRollbackAfterPublication(t *testing.T) {
	p, plan := mixed(t)
	head := filepath.Join(p.USB, ManifestFileName)
	initial, base := read(t, head), read(t, p.Base)
	fault := errors.New("disconnect before base commit")
	guard := func() error {
		data, err := os.ReadFile(head)
		if err != nil {
			return err
		}
		if string(data) != initial {
			return fault
		}
		return nil
	}
	if _, err := Apply(t.Context(), p, plan, true, guard); !errors.Is(err, fault) || errors.Is(err, ErrRecovery) {
		t.Fatal(err)
	}
	if read(t, head) != initial || read(t, p.Base) != base {
		t.Fatal("wrong base or remote after rollback")
	}
	expect(t, p.Local, "goneB", "old")
	expect(t, p.USB, "goneA", "old")
	expect(t, p.Local, "b", "old")
	expect(t, p.USB, "a", "old")
	noFile(t, filepath.Join(p.USB, "docs"))
	clean(t, p)
	execute(t, p, plan, 9)
}
func TestPreserveExternalEditWhileRollingBack(t *testing.T) {
	p, plan := mixed(t)
	guard := func() error {
		if data, _ := os.ReadFile(filepath.Join(p.USB, "a")); string(data) == "new" {
			put(t, p.USB, "a", "user edit")
			return errors.New("stop")
		}
		return nil
	}
	if _, err := Apply(t.Context(), p, plan, true, guard); !errors.Is(err, ErrRecovery) {
		t.Fatal(err)
	}
	expect(t, p.USB, "a", "user edit")
	expect(t, p.USB, workDir+"/old-0", "old")
	if !strings.Contains(read(t, filepath.Join(p.USB, workDir, "journal.json")), `"path":"a"`) {
		t.Fatal("missing journal")
	}
	if err := p.Check(); !errors.Is(err, ErrRecovery) {
		t.Fatal("no recovery barrier", err)
	}
}
func TestInvalidPathsAndActions(t *testing.T) {
	for _, name := range []string{"../bad", "/bad", "a\\b", "x:stream", "CON", "x/NUL.txt", "a.", "a ", "a//b", "a/../x", workDir, "a/" + FolderMarkerName, ManifestFileName} {
		if validPath(name) {
			t.Errorf("accepted %q", name)
		}
	}
	for _, name := range []string{"a/sub", "A", "Docs/extra", "../outside"} {
		_, prep := mixed(t)
		prep.Target[name] = entry{RelPath: name}
		if _, err := Describe(prep); !errors.Is(err, ErrPath) {
			t.Fatal(name, err)
		}
	}
	_, plan := mixed(t)
	plan.Plan.Operations[0].Action = Download
	if _, err := Describe(plan); !errors.Is(err, ErrPlan) {
		t.Fatal(err)
	}
	_, plan = mixed(t)
	plan.Plan.Operations = plan.Plan.Operations[1:]
	if _, err := Describe(plan); !errors.Is(err, ErrPlan) {
		t.Fatal(err)
	}
	root := t.TempDir()
	sub := filepath.Join(root, "usb")
	must(t, os.Mkdir(sub, 0700))
	if !errors.Is(checkRoots(root, sub, false), ErrPath) || !errors.Is(checkRoots(root, root, false), ErrPath) {
		t.Fatal("overlapping roots accepted")
	}
}
func TestLargeFileAndConvergence(t *testing.T) {
	p := paths(t)
	data := bytes.Repeat([]byte{7}, 3*1024*1024+15)
	put(t, p.Local, "a", string(data))
	put(t, p.USB, "a", string(data))
	base, local, remote := &Manifest{Revision: 1, Entries: tree{}}, manifest(t, p.Local, 0), manifest(t, p.USB, 2)
	must(t, SaveManifest(p.Base, base))
	head := filepath.Join(p.USB, ManifestFileName)
	must(t, SaveManifest(head, remote))
	original := read(t, head)
	plan := &PreparedSync{Base: base, Local: local, Remote: remote, Target: remote.Entries}
	execute(t, p, plan, 2)
	if read(t, head) != original {
		t.Fatal("convergence wrote USB")
	}
	put(t, p.Local, "a", string(data)+"new")
	local = manifest(t, p.Local, 0)
	plan = &PreparedSync{Base: mustBase(t, p.Base), Local: local, Remote: remote, Target: local.Entries}
	plan.Plan.Operations = []PlannedChange{{Action: Upload, Path: "a"}}
	execute(t, p, plan, 3)
	if got := sha256.Sum256([]byte(read(t, filepath.Join(p.USB, "a")))); got != local.Entries["a"].ContentHash {
		t.Fatal("bad copy")
	}
}
func mustBase(t *testing.T, path string) *Manifest {
	m, err := LoadBaseManifest(path)
	must(t, err)
	return m
}

func TestInspectIsReadOnlyAndRejectsBrokenCopy(t *testing.T) {
	p, plan := mixed(t)
	info, err := Inspect(t.Context(), p, plan)
	must(t, err)
	if info.Deletes != 2 || len(info.Operations) != 6 || info.Bytes != 11 {
		t.Fatal(info)
	}
	clean(t, p)
	expect(t, p.Local, "b", "old")
	expect(t, p.USB, "a", "old")
	must(t, os.Remove(filepath.Join(p.USB, "b")))
	if _, err := Inspect(t.Context(), p, plan); !errors.Is(err, ErrStalePlan) {
		t.Fatal(err)
	}
}

func TestRollbackBeforeCleanup(t *testing.T) {
	p, plan := mixed(t)
	head := filepath.Join(p.USB, ManifestFileName)
	initial, base := read(t, head), read(t, p.Base)
	guard := func() error {
		if read(t, p.Base) != base {
			return context.Canceled
		}
		return nil
	}
	_, err := Apply(t.Context(), p, plan, true, guard)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrRecovery) {
		t.Fatal(err)
	}
	if read(t, head) != initial || read(t, p.Base) != base {
		t.Fatal("late cancellation left a new manifest")
	}
	expect(t, p.Local, "b", "old")
	expect(t, p.USB, "a", "old")
	expect(t, p.Local, "goneB", "old")
	expect(t, p.USB, "goneA", "old")
	clean(t, p)
}

func TestMissingStagedFile(t *testing.T) {
	p, plan := mixed(t)
	head := filepath.Join(p.USB, ManifestFileName)
	initial, base := read(t, head), read(t, p.Base)
	removed := false
	guard := func() error {
		// Interrupt the first remote replacement after both sides have staged.
		if !removed {
			if _, err := os.Stat(filepath.Join(p.USB, workDir, "journal.json")); err == nil {
				must(t, os.Remove(filepath.Join(p.USB, workDir, "new-0")))
				removed = true
			}
		}
		return nil
	}
	_, err := Apply(t.Context(), p, plan, true, guard)
	if !removed || err == nil || errors.Is(err, ErrRecovery) {
		t.Fatal(err)
	}
	if read(t, head) != initial || read(t, p.Base) != base {
		t.Fatal("install failure published new manifests")
	}
	expect(t, p.Local, "b", "old")
	expect(t, p.USB, "a", "old")
	expect(t, p.Local, "goneB", "old")
	expect(t, p.USB, "goneA", "old")
	clean(t, p)
}

func TestSpaceForBothDestinations(t *testing.T) {
	p, plan := mixed(t)
	s, err := Describe(plan)
	must(t, err)
	for _, tc := range []struct {
		local, usb uint64
		short      bool
	}{{3, 8, false}, {2, 8, true}, {3, 7, true}} {
		count := func(dir string) (uint64, error) {
			if dir == p.Local {
				return tc.local, nil
			}
			if dir == p.USB {
				return tc.usb, nil
			}
			t.Fatal(dir)
			return 0, nil
		}
		err := checkSpace(p, s, plan.Target, count)
		if errors.Is(err, ErrSpace) != tc.short || !tc.short && err != nil {
			t.Fatalf("%+v: %v", tc, err)
		}
	}
}

func TestNewComputerStartsWithDownload(t *testing.T) {
	pc, other := paths(t), paths(t)
	other.USB = pc.USB
	put(t, pc.Local, "docs/работа.txt", "A0")
	put(t, pc.Local, "notes", "B0")
	link := func(p Paths) error { return InitializeBaseManifest(t.Context(), p.Local, p.USB, p.Base) }
	must(t, link(pc))
	if err := link(other); !errors.Is(err, ErrMetadataOnly) {
		t.Fatal(err)
	}
	noFile(t, other.Base)
	execute(t, pc, cli(t, pc), 2)
	head := filepath.Join(pc.USB, ManifestFileName)
	initial := read(t, head)
	must(t, link(other))
	if b := mustBase(t, other.Base); b.Revision != 0 || len(b.Entries) != 0 {
		t.Fatal(b)
	}
	noFile(t, filepath.Join(other.Local, "notes"))
	put(t, other.Local, "later", "mine")
	_, err := PrepareSync(t.Context(), other.Local, other.USB, other.Base, os.Getenv("SYNC_CORE_EXE"))
	if err == nil {
		t.Fatal("upload attempted before the first download")
	}
	must(t, os.Remove(filepath.Join(other.Local, "later")))
	plan := cli(t, other)
	summary, err := Inspect(t.Context(), other, plan)
	must(t, err)
	if summary.Publish || summary.Deletes != 0 || len(summary.Operations) != 3 {
		t.Fatal(summary)
	}
	for _, op := range summary.Operations {
		if op.Action != Download {
			t.Fatal(op)
		}
	}
	execute(t, other, plan, 2)
	expect(t, other.Local, "docs/работа.txt", "A0")
	expect(t, other.Local, "notes", "B0")
	if read(t, head) != initial {
		t.Fatal("first download modified the USB")
	}
	put(t, other.Local, "notes", "B1")
	execute(t, other, cli(t, other), 3)
	execute(t, pc, cli(t, pc), 3)
	expect(t, pc.Local, "notes", "B1")
}
