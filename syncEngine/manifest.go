package syncEngine

import (
	"bytes"
	"crypto/sha256"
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
	// USB2 has a SHA-256 footer and supports explicit directory entries.
	// Accept old USBM snapshots as input but never silently downgrade USB2.
	v2 := string(data[:4]) == "USB2"
	if v2 {
		if len(data) < manifestHeaderSize+sha256.Size || data[21] != 2 {
			return nil, ErrInvalidManifest
		}
		body := data[:len(data)-sha256.Size]
		sum := sha256.Sum256(body)
		if !bytes.Equal(sum[:], data[len(body):]) {
			return nil, ErrCorruptedEntries
		}
		data = body
	}
	if (!v2 && (string(data[:4]) != manifestMagic || data[21] != 0)) || data[20] > 1 || data[22] != 0 || data[23] != 0 {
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
		if v2 && entry.Size == -1 {
			if entry.ContentHash != directoryHash || entry.ModTimeUnix != 0 {
				return nil, ErrCorruptedEntries
			}
			entry = directory(entry.RelPath)
		}
		if _, exists := entries[entry.RelPath]; exists || entry.Size < 0 || !validPath(entry.RelPath) {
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
	for k, entry := range m.Entries {
		if entry.RelPath != k || entry.Size < 0 || !validPath(k) {
			return ErrPath
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var buf bytes.Buffer
	var hdr [manifestHeaderSize]byte
	copy(hdr[0:4], "USB2")
	hdr[21] = 2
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
		size := uint64(e.Size)
		if e.Directory {
			if e != directory(k) {
				return ErrInvalidManifest
			}
			size = ^uint64(0)
		}
		binary.LittleEndian.PutUint64(meta[0:8], size)
		binary.LittleEndian.PutUint64(meta[8:16], uint64(e.ModTimeUnix))
		binary.LittleEndian.PutUint16(meta[16:18], uint16(len(e.RelPath)))
		buf.Write(meta[:])
		buf.WriteString(e.RelPath)
	}

	if err := os.MkdirAll(filepath.Dir(filePath), 0o700); err != nil {
		return err
	}
	sum := sha256.Sum256(buf.Bytes())
	buf.Write(sum[:])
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
