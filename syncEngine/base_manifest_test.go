package syncEngine

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestBaseManifestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pc", "base_manifest.bin")
	entry := FileEntry{
		RelPath: "docs/отчёт.txt", ContentHash: [32]byte{0: 1, 31: 255},
		Size: 123, ModTimeUnix: 456,
	}
	want := &Manifest{
		Revision: 7, ScanTimeUnix: 789,
		Entries: map[string]FileEntry{entry.RelPath: entry},
	}
	if err := SaveBaseManifest(path, want); err != nil {
		t.Fatal(err)
	}
	got, err := LoadBaseManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Revision != want.Revision || got.ScanTimeUnix != want.ScanTimeUnix ||
		len(got.Entries) != 1 || got.Entries[entry.RelPath] != entry {
		t.Fatalf("снимок изменился после загрузки: %+v", got)
	}

	empty := &Manifest{Revision: 8, Entries: map[string]FileEntry{}}
	if err := SaveBaseManifest(path, empty); err != nil {
		t.Fatal(err)
	}
	got, err = LoadBaseManifest(path)
	if err != nil || got.Revision != 8 || got.Entries == nil || len(got.Entries) != 0 {
		t.Fatalf("пустая папка: %+v, %v", got, err)
	}
}

func TestBaseManifestMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.bin")
	if base, err := LoadBaseManifest(path); base != nil || !errors.Is(err, ErrBaseManifestNotFound) {
		t.Fatalf("отсутствующая история: %+v, %v", base, err)
	}
	cache, err := LoadManifest(path)
	if err != nil || cache.Entries == nil || len(cache.Entries) != 0 {
		t.Fatalf("отсутствующий кеш: %+v, %v", cache, err)
	}
}

func TestBaseManifestCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "base_manifest.bin")
	header := make([]byte, manifestHeaderSize)
	copy(header, manifestMagic)
	binary.LittleEndian.PutUint32(header[16:20], 1)
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"empty file", nil, ErrInvalidManifest},
		{"bad magic", make([]byte, manifestHeaderSize), ErrInvalidManifest},
		{"truncated entry", header, ErrCorruptedEntries},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, tc.data, 0o600); err != nil {
				t.Fatal(err)
			}
			if got, err := LoadBaseManifest(path); got != nil || !errors.Is(err, tc.want) {
				t.Fatalf("получено %+v, %v, ожидалась ошибка %v", got, err, tc.want)
			}
		})
	}
}

func TestBaseManifestRejectsUnavailableSnapshot(t *testing.T) {
	path := filepath.Join(t.TempDir(), "base_manifest.bin")
	if err := SaveBaseManifest(path, &Manifest{Revision: 3, Entries: map[string]FileEntry{}}); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []*Manifest{nil, {Entries: nil}} {
		if err := SaveBaseManifest(path, invalid); !errors.Is(err, ErrInvalidManifest) {
			t.Fatalf("ожидалась ошибка для недоступного снимка, получено %v", err)
		}
	}
	if got, err := LoadBaseManifest(path); err != nil || got.Revision != 3 {
		t.Fatalf("исходный снимок потерян: %+v, %v", got, err)
	}
}
