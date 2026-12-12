package syncEngine

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestEmptyDirectoryAndDeletedParent(t *testing.T) {
	a, b := paths(t), paths(t)
	b.USB = a.USB
	sub := "документы/отчёты"
	must(t, os.MkdirAll(filepath.Join(a.Local, sub), 0700))
	put(t, a.Local, ".tmp-user", "my file")
	must(t, InitializeBaseManifest(t.Context(), a.Local, a.USB, a.Base))
	execute(t, a, cli(t, a), 2)
	must(t, InitializeBaseManifest(t.Context(), b.Local, b.USB, b.Base))
	execute(t, b, cli(t, b), 2)
	expect(t, b.Local, ".tmp-user", "my file")
	if st, err := os.Stat(filepath.Join(b.Local, sub)); err != nil || !st.IsDir() {
		t.Fatal(st, err)
	}
	must(t, os.Remove(filepath.Join(a.Local, sub)))
	must(t, os.Remove(filepath.Join(a.Local, "документы")))
	put(t, b.Local, sub+"/new", "keep")
	pending := cli(t, a)
	sum, err := Describe(pending)
	must(t, err)
	if sum.Deletes != 2 {
		t.Fatal(sum)
	}
	if _, err := Apply(t.Context(), a, pending, false, nil); !errors.Is(err, ErrConfirm) {
		t.Fatal(err)
	}
	execute(t, a, pending, 3)
	noFile(t, filepath.Join(a.USB, "документы"))
	conflict := cli(t, b)
	if len(conflict.Plan.Conflicts) == 0 || len(conflict.Plan.Operations) != 0 {
		t.Fatal(conflict.Plan)
	}
	expect(t, b.Local, sub+"/new", "keep")
	must(t, os.Remove(filepath.Join(b.Local, sub, "new")))
	execute(t, b, cli(t, b), 3)
	noFile(t, filepath.Join(b.Local, "документы"))
}

func TestDirectoryDeleteRollback(t *testing.T) {
	p := paths(t)
	put(t, p.Local, "dir/nested/user.txt", "old")
	must(t, InitializeBaseManifest(t.Context(), p.Local, p.USB, p.Base))
	execute(t, p, cli(t, p), 2)
	must(t, os.Remove(filepath.Join(p.Local, "dir/nested/user.txt")))
	must(t, os.Remove(filepath.Join(p.Local, "dir/nested")))
	must(t, os.Remove(filepath.Join(p.Local, "dir")))
	stop := errors.New("abort after folder removal")
	guard := func() error {
		if _, err := os.Stat(filepath.Join(p.USB, "dir")); os.IsNotExist(err) {
			return stop
		}
		return nil
	}
	_, err := Apply(t.Context(), p, cli(t, p), true, guard)
	if !errors.Is(err, stop) || errors.Is(err, ErrRecovery) {
		t.Fatal(err)
	}
	expect(t, p.USB, "dir/nested/user.txt", "old")
	clean(t, p)
}

func TestManifestIntegrityAndOldFormat(t *testing.T) {
	f := filepath.Join(t.TempDir(), "manifest")
	m := &Manifest{Revision: 3, Entries: tree{"имя": {RelPath: "имя", Size: 5}}}
	must(t, SaveManifest(f, m))
	encoded := []byte(read(t, f))
	if string(encoded[:4]) != "USB2" {
		t.Fatal("wrong version")
	}
	for _, i := range []int{8, 12, 22, 30, len(encoded) - 1} {
		altered := append([]byte(nil), encoded...)
		altered[i] ^= 7
		must(t, os.WriteFile(f, altered, 0600))
		if _, err := LoadBaseManifest(f); err == nil {
			t.Fatalf("corruption at %d was accepted", i)
		}
	}
	prior := encoded[:len(encoded)-32]
	copy(prior, "USBM")
	prior[21] = 0
	must(t, os.WriteFile(f, prior, 0600))
	got, err := LoadBaseManifest(f)
	must(t, err)
	if got.Entries["имя"] != m.Entries["имя"] {
		t.Fatal(got)
	}
}
