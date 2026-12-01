package usbVault

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// InitTape создаёт новый бинарный файл (42 байта заголовка) с мастер-паролем.
func InitTape(vaultPath, password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль не может быть пустым")
	}

	salt, err := generateSalt()
	if err != nil {
		return fmt.Errorf("ошибка генерации соли: %w", err)
	}

	hdr := Header{
		Status:   StatusInitialized,
		Salt:     salt,
		PassHash: derivePassHash(password, salt[:]),
		PCCount:  0,
	}

	rawHeader := marshalHeader(hdr)
	return writeFileAtomic(vaultPath, rawHeader[:])
}

// LoadAllRecords считывает заголовок и все 192-байтовые ячейки зарегистрированных ПК.
func LoadAllRecords(vaultPath string) (Header, []PCRecord, error) {
	data, err := os.ReadFile(vaultPath)
	if err != nil {
		return Header{}, nil, err
	}
	if len(data) < HeaderSize {
		return Header{}, nil, ErrInvalidHeader
	}

	var hdrBuf [HeaderSize]byte
	copy(hdrBuf[:], data[:HeaderSize])
	hdr, err := unmarshalHeader(hdrBuf)
	if err != nil {
		return Header{}, nil, err
	}

	body := data[HeaderSize:]
	if len(body) != int(hdr.PCCount)*RecordSize {
		return Header{}, nil, ErrCorruptedTape
	}

	records := make([]PCRecord, 0, hdr.PCCount)
	for i := 0; i < int(hdr.PCCount); i++ {
		offset := i * RecordSize
		var recBuf [RecordSize]byte
		copy(recBuf[:], body[offset:offset+RecordSize])
		records = append(records, unmarshalRecord(recBuf))
	}
	return hdr, records, nil
}

// FindPCByHWID ищет компьютер в ленте по 16-байтовому аппаратному отпечатку.
func FindPCByHWID(vaultPath string, targetHWID [16]byte) (*PCRecord, int, error) {
	_, records, err := LoadAllRecords(vaultPath)
	if err != nil {
		return nil, -1, err
	}
	for idx := range records {
		if records[idx].HWID == targetHWID {
			return &records[idx], idx, nil
		}
	}
	return nil, -1, nil
}

// RegisterPC проверяет пароль, добавляет 192-байтовую ячейку ПК и увеличивает PCCount.
func RegisterPC(vaultPath, password string, rec PCRecord) error {
	hdr, records, err := LoadAllRecords(vaultPath)
	if err != nil {
		return err
	}
	if !VerifyPassword(hdr, password) {
		return ErrInvalidPassword
	}
	for _, r := range records {
		if r.HWID == rec.HWID {
			return ErrPCAlreadyExists
		}
	}

	hdr.PCCount++
	rawHdr := marshalHeader(hdr)
	rawRec := marshalRecord(rec)

	var out bytes.Buffer
	out.Grow(HeaderSize + (len(records)+1)*RecordSize)
	out.Write(rawHdr[:])
	for _, r := range records {
		b := marshalRecord(r)
		out.Write(b[:])
	}
	out.Write(rawRec[:])

	return writeFileAtomic(vaultPath, out.Bytes())
}

// UpdatePCFolderPath перезаписывает только поле пути (128 байт) в ячейке с индексом index.
func UpdatePCFolderPath(vaultPath string, index int, newFolderPath string) error {
	f, err := os.OpenFile(vaultPath, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	var hdrBuf [HeaderSize]byte
	if _, err := io.ReadFull(f, hdrBuf[:]); err != nil {
		return ErrInvalidHeader
	}
	hdr, err := unmarshalHeader(hdrBuf)
	if err != nil {
		return err
	}
	if index < 0 || uint32(index) >= hdr.PCCount {
		return ErrRecordOutOfRange
	}

	var pathBuf [folderPathSize]byte
	writeFixedUTF8(pathBuf[:], newFolderPath)

	writeOffset := recordOffset(index) + folderPathOffset
	if _, err := f.WriteAt(pathBuf[:], writeOffset); err != nil {
		return err
	}
	return f.Sync()
}

// DeletePCAt удаляет ПК по индексу за O(1) методом swap-remove и укорачивает файл.
func DeletePCAt(vaultPath string, index int) error {
	f, err := os.OpenFile(vaultPath, os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()

	var hdrBuf [HeaderSize]byte
	if _, err := io.ReadFull(f, hdrBuf[:]); err != nil {
		return ErrInvalidHeader
	}
	hdr, err := unmarshalHeader(hdrBuf)
	if err != nil {
		return err
	}
	if index < 0 || uint32(index) >= hdr.PCCount {
		return ErrRecordOutOfRange
	}

	lastIdx := int(hdr.PCCount) - 1
	if index != lastIdx {
		var lastRecBuf [RecordSize]byte
		if _, err := f.ReadAt(lastRecBuf[:], recordOffset(lastIdx)); err != nil {
			return err
		}
		if _, err := f.WriteAt(lastRecBuf[:], recordOffset(index)); err != nil {
			return err
		}
	}

	hdr.PCCount--
	newHdrBuf := marshalHeader(hdr)
	if _, err := f.WriteAt(newHdrBuf[:], 0); err != nil {
		return err
	}
	if err := f.Truncate(recordOffset(int(hdr.PCCount))); err != nil {
		return err
	}
	return f.Sync()
}
