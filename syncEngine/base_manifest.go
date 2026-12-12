package syncEngine

import (
	"errors"
	"os"
)

var ErrBaseManifestNotFound = errors.New("снимок последней успешной синхронизации не найден")

// LoadBaseManifest загружает историю ПК. Отсутствие истории нельзя считать пустой папкой.
func LoadBaseManifest(filePath string) (*Manifest, error) {
	m, err := readManifest(filePath)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrBaseManifestNotFound
	}
	return m, err
}

// SaveBaseManifest сохраняет согласованное состояние ПК после успешной синхронизации.
// Для пустой папки нужна пустая карта. nil означает, что снимок недоступен.
func SaveBaseManifest(filePath string, m *Manifest) error {
	if m == nil || m.Entries == nil {
		return ErrInvalidManifest
	}
	return SaveManifest(filePath, m)
}
