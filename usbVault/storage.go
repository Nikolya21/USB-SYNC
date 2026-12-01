package usbVault

import (
	"io"
	"os"
	"path/filepath"
)

// recordOffset вычисляет смещение n-го ПК в байтах: 42 + n * 192.
func recordOffset(index int) int64 {
	return int64(HeaderSize + index*RecordSize)
}

// ReadHeader читает первые 42 байта файла ленты.
func ReadHeader(vaultPath string) (Header, error) {
	var hdr Header
	f, err := os.Open(vaultPath)
	if err != nil {
		return hdr, err
	}
	defer f.Close()

	var buf [HeaderSize]byte
	if _, err := io.ReadFull(f, buf[:]); err != nil {
		return hdr, ErrInvalidHeader
	}
	return unmarshalHeader(buf)
}

// ReadRecordAt читает одну 192-байтовую запись по индексу n (0-based).
func ReadRecordAt(vaultPath string, index int) (PCRecord, error) {
	f, err := os.Open(vaultPath)
	if err != nil {
		return PCRecord{}, err
	}
	defer f.Close()

	var hdrBuf [HeaderSize]byte
	if _, err := io.ReadFull(f, hdrBuf[:]); err != nil {
		return PCRecord{}, ErrInvalidHeader
	}
	hdr, err := unmarshalHeader(hdrBuf)
	if err != nil {
		return PCRecord{}, err
	}
	if index < 0 || uint32(index) >= hdr.PCCount {
		return PCRecord{}, ErrRecordOutOfRange
	}

	var recBuf [RecordSize]byte
	if _, err := f.ReadAt(recBuf[:], recordOffset(index)); err != nil {
		return PCRecord{}, err
	}
	return unmarshalRecord(recBuf), nil
}

func writeFileAtomic(targetPath string, data []byte) error {
	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".vault-*.tmp")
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
