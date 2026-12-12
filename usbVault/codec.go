package usbVault

import (
	"bytes"
	"encoding/binary"
	"strings"
	"unicode/utf8"
)

func marshalHeader(h Header) [HeaderSize]byte {
	var buf [HeaderSize]byte
	copy(buf[0:4], magicBytes)
	buf[4] = h.Status
	buf[5] = 0
	copy(buf[6:22], h.Salt[:])
	copy(buf[22:38], h.PassHash[:])
	binary.LittleEndian.PutUint32(buf[38:42], h.PCCount)
	return buf
}

func unmarshalHeader(buf [HeaderSize]byte) (Header, error) {
	var h Header
	if string(buf[0:4]) != magicBytes || buf[4] != StatusInitialized || buf[5] != 0 {
		return h, ErrInvalidHeader
	}
	h.Status = buf[4]
	copy(h.Salt[:], buf[6:22])
	copy(h.PassHash[:], buf[22:38])
	h.PCCount = binary.LittleEndian.Uint32(buf[38:42])
	return h, nil
}

func marshalRecord(r PCRecord) [RecordSize]byte {
	var buf [RecordSize]byte
	copy(buf[hwidOffset:hwidOffset+hwidSize], r.HWID[:])
	writeFixedUTF8(buf[modelOffset:modelOffset+modelSize], r.Model)
	writeFixedUTF8(buf[folderPathOffset:folderPathOffset+folderPathSize], r.FolderPath)
	return buf
}

func unmarshalRecord(buf [RecordSize]byte) PCRecord {
	var r PCRecord
	copy(r.HWID[:], buf[hwidOffset:hwidOffset+hwidSize])
	r.Model = readFixedUTF8(buf[modelOffset : modelOffset+modelSize])
	r.FolderPath = readFixedUTF8(buf[folderPathOffset : folderPathOffset+folderPathSize])
	return r
}

func writeFixedUTF8(dst []byte, s string) {
	s = strings.TrimSpace(s)
	if len(s) > len(dst) {
		for len(s) > len(dst) {
			_, size := utf8.DecodeLastRuneInString(s)
			s = s[:len(s)-size]
		}
	}
	copy(dst, s)
}

func readFixedUTF8(src []byte) string {
	if idx := bytes.IndexByte(src, 0); idx != -1 {
		src = src[:idx]
	}
	return string(src)
}
