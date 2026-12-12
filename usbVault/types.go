package usbVault

import (
	"errors"
)

const (
	VaultFileName = ".vault.bin"
	magicBytes    = "USBV"

	HeaderSize = 42
	RecordSize = 192

	StatusUninitialized uint8 = 0
	StatusInitialized   uint8 = 1

	// Смещения и размеры полей внутри 192-байтовой ячейки ПК
	hwidOffset       = 0
	hwidSize         = 16
	modelOffset      = 16
	modelSize        = 48
	folderPathOffset = 64
	folderPathSize   = 128
)

var (
	ErrAlreadyInitialized = errors.New("на этом накопителе уже есть реестр ПК")
	ErrInvalidHeader      = errors.New("некорректный заголовок бинарного файла флешки")
	ErrCorruptedTape      = errors.New("размер ленты не кратен 192 байтам после заголовка")
	ErrInvalidPassword    = errors.New("неверный мастер-пароль")
	ErrPCAlreadyExists    = errors.New("этот ПК уже зарегистрирован на флешке")
	ErrRecordOutOfRange   = errors.New("индекс записи ПК выходит за пределы ленты")
)

type Header struct {
	Status   uint8
	Salt     [16]byte
	PassHash [16]byte
	PCCount  uint32
}

type PCRecord struct {
	HWID       [16]byte
	Model      string
	FolderPath string
}
