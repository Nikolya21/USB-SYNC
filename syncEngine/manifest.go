package syncEngine

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

const (
	manifestMagic      = "USBM"
	manifestHeaderSize = 24
)

type Manifest struct {
	ScanTimeUnix int64
	Revision     uint32
	MetadataOnly bool // На USB опубликован исходный снимок без копии файлов.
	Entries      map[string]FileEntry
}

// LoadManifest читает бинарный манифест с диска. Если файла ещё нет, возвращает пустой манифест без ошибки.
func LoadManifest(filePath string) (*Manifest, error) {
	m, err := readManifest(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return &Manifest{Entries: make(map[string]FileEntry)}, nil
	}
	return m, err
}

func readManifest(filePath string) (*Manifest, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, err
	}

	if len(data) < manifestHeaderSize {
		return nil, ErrInvalidManifest
	}
	if string(data[0:4]) != manifestMagic || data[20] > 1 {
		return nil, ErrInvalidManifest
	}

	scanTime := int64(binary.LittleEndian.Uint64(data[4:12]))
	revision := binary.LittleEndian.Uint32(data[12:16])
	count := binary.LittleEndian.Uint32(data[16:20])

	r := bytes.NewReader(data[manifestHeaderSize:])
	// Проверяем счётчик до выделения памяти под записи из заголовка.
	const minEntrySize = 32 + 18 // SHA-256 и метаданные без пути
	if uint64(count) > uint64(r.Len()/minEntrySize) {
		return nil, ErrCorruptedEntries
	}
	entries := make(map[string]FileEntry, count)

	for i := uint32(0); i < count; i++ {
		var entry FileEntry
		if _, err := io.ReadFull(r, entry.ContentHash[:]); err != nil {
			return nil, ErrCorruptedEntries
		}

		var meta [18]byte // Size (8) + ModTimeUnix (8) + PathLen (2)
		if _, err := io.ReadFull(r, meta[:]); err != nil {
			return nil, ErrCorruptedEntries
		}
		entry.Size = int64(binary.LittleEndian.Uint64(meta[0:8]))
		entry.ModTimeUnix = int64(binary.LittleEndian.Uint64(meta[8:16]))
		pathLen := binary.LittleEndian.Uint16(meta[16:18])

		pathBytes := make([]byte, pathLen)
		if _, err := io.ReadFull(r, pathBytes); err != nil {
			return nil, ErrCorruptedEntries
		}
		entry.RelPath = string(pathBytes)
		if _, exists := entries[entry.RelPath]; exists {
			return nil, ErrCorruptedEntries
		}
		entries[entry.RelPath] = entry
	}

	if r.Len() != 0 {
		return nil, ErrCorruptedEntries
	}

	return &Manifest{
		ScanTimeUnix: scanTime,
		Revision:     revision,
		MetadataOnly: data[20] == 1,
		Entries:      entries,
	}, nil
}

// SaveManifest атомарно записывает бинарный манифест на диск.
func SaveManifest(filePath string, m *Manifest) error {
	keys := make([]string, 0, len(m.Entries))
	for k := range m.Entries {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	var hdr [manifestHeaderSize]byte
	copy(hdr[0:4], manifestMagic)
	binary.LittleEndian.PutUint64(hdr[4:12], uint64(m.ScanTimeUnix))
	binary.LittleEndian.PutUint32(hdr[12:16], m.Revision)
	binary.LittleEndian.PutUint32(hdr[16:20], uint32(len(keys)))
	if m.MetadataOnly {
		hdr[20] = 1 // Ранее зарезервированный байт. У старых полных копий равен нулю.
	}
	buf.Write(hdr[:])

	var meta [18]byte
	for _, k := range keys {
		e := m.Entries[k]
		buf.Write(e.ContentHash[:])
		binary.LittleEndian.PutUint64(meta[0:8], uint64(e.Size))
		binary.LittleEndian.PutUint64(meta[8:16], uint64(e.ModTimeUnix))
		binary.LittleEndian.PutUint16(meta[16:18], uint16(len(e.RelPath)))
		buf.Write(meta[:])
		buf.WriteString(e.RelPath)
	}

	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		return err
	}
	return writeBytesAtomic(filePath, buf.Bytes())
}

func writeBytesAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".tmp-manifest-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()

	cleanup := true
	defer func() {
		if cleanup {
			_ = tmp.Close()
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}

	cleanup = false
	return nil
}
