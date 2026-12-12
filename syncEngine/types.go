package syncEngine

import (
	"errors"
)

const (
	ManifestFileName = ".usb_sync_manifest.bin"
	FolderMarkerName = ".usb_sync_folder.json"

	// racyWindowSeconds — защита от коллизий на FAT32/exFAT, где точность ModTime равна 2 секундам.
	racyWindowSeconds = 2
)

var (
	ErrInvalidManifest  = errors.New("некорректный заголовок бинарного манифеста")
	ErrCorruptedEntries = errors.New("файл манифеста повреждён или обрезан")
)

type ActionType uint8

const (
	ActionSkip ActionType = iota
	ActionCreate
	ActionUpdate
	ActionMove
	ActionDelete
)

type FileEntry struct {
	Directory   bool
	RelPath     string   // Относительный путь с прямыми слешами '/' (например, "docs/2026/plan.docx")
	ContentHash [32]byte // SHA-256 содержимого файла
	Size        int64    // Размер в байтах
	ModTimeUnix int64    // Unix-время последней модификации (в наносекундах)
}

// SyncOperation представляет одно запланированное действие над файлом.
type SyncOperation struct {
	Action  ActionType
	RelPath string
	OldPath string // Заполняется только для ActionMove
	Entry   FileEntry
}

// SyncStats возвращает сводку выполненной синхронизации.
type SyncStats struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Moved   int `json:"moved"`
	Deleted int `json:"deleted"`
	Skipped int `json:"skipped"`
}
