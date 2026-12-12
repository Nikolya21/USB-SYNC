package folders

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const markerVersion = 1

var (
	ErrMarkerInvalid   = errors.New("маркер папки повреждён или подделан")
	ErrFolderMismatch  = errors.New("идентификатор папки не совпадает с закреплённым")
	ErrFolderNotLocked = errors.New("папка ещё не зафиксирована")
	ErrAlreadyLocked   = errors.New("папка уже зафиксирована и не может быть переназначена")
)

type markerEnvelope struct {
	Version int    `json:"version"`
	Data    string `json:"data"` // base64(nonce || ciphertext)
	Sig     string `json:"sig"`  // hex(HMAC-SHA256(macKey, nonce || ciphertext))
}

type markerPayload struct {
	FolderID        string `json:"folder_id"`
	USBTargetSubdir string `json:"usb_target_subdir"`
}

type persistedFolderState struct {
	FolderID        string `json:"folder_id"`
	LastPath        string `json:"last_path,omitempty"`
	USBTargetSubdir string `json:"usb_target_subdir"`
	Locked          bool   `json:"locked"`
}

type TrackedFolderStore struct {
	mu              sync.RWMutex
	folderID        string
	lastPath        string
	locked          bool
	configPath      string
	usbTargetSubdir string
	markerName      string
	encKey          []byte // 32 байта для XChaCha20-Poly1305
	macKey          []byte // 32 байта для HMAC-SHA256
}

// NewTrackedFolderStore выводит независимые ключи шифрования и HMAC из rootSecret
// и загружает сохранённое состояние, если папка уже была зафиксирована ранее.
func NewTrackedFolderStore(rootSecret []byte, configPath, markerName string) (*TrackedFolderStore, error) {
	if len(rootSecret) == 0 {
		return nil, errors.New("пустой rootSecret")
	}
	if configPath == "" || markerName == "" {
		return nil, errors.New("configPath и markerName не должны быть пустыми")
	}

	encKey, macKey, err := deriveSubkeys(rootSecret)
	if err != nil {
		return nil, err
	}

	store := &TrackedFolderStore{
		configPath: configPath,
		markerName: markerName,
		encKey:     encKey,
		macKey:     macKey,
	}

	if raw, err := os.ReadFile(configPath); err == nil {
		var st persistedFolderState
		if json.Unmarshal(raw, &st) != nil || !st.Locked || len(st.FolderID) != 32 || !filepath.IsAbs(st.LastPath) ||
			(st.USBTargetSubdir != "" && !filepath.IsLocal(st.USBTargetSubdir)) {
			return nil, ErrMarkerInvalid
		}
		if _, err := hex.DecodeString(st.FolderID); err != nil {
			return nil, ErrMarkerInvalid
		}
		if st.Locked {
			store.folderID = st.FolderID
			store.lastPath = st.LastPath
			store.usbTargetSubdir = st.USBTargetSubdir
			if store.usbTargetSubdir == "" {
				store.usbTargetSubdir = ".usb_sync_data"
			}
			store.locked = true
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	return store, nil
}

// IsLocked возвращает true, если начальная папка уже зафиксирована.
func (s *TrackedFolderStore) IsLocked() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.locked
}

// FolderID возвращает уникальный идентификатор закреплённой папки.
func (s *TrackedFolderStore) FolderID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.folderID
}

// LastPath возвращает последний известный путь к закреплённой папке.
func (s *TrackedFolderStore) LastPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastPath
}

// LockInitialFolder фиксирует выбранную локальную папку, связывает её с папкой на флешке
// и создаёт в локальной папке зашифрованный и подписанный маркер .usb_sync_folder.json.
func (s *TrackedFolderStore) LockInitialFolder(ctx context.Context, dirPath, usbRoot, usbSubdir string) (string, error) {
	return s.LockInitialFolderWithSetup(ctx, dirPath, usbRoot, usbSubdir, nil)
}

// LockInitialFolderWithSetup проверяет и подготавливает исходный снимок до фиксации папки.
// setup вызывается под блокировкой и не должен обращаться к этому хранилищу.
func (s *TrackedFolderStore) LockInitialFolderWithSetup(ctx context.Context, dirPath, usbRoot, usbSubdir string, setup func(folderID string) error) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.locked {
		return "", ErrAlreadyLocked
	}

	absDir, err := filepath.Abs(filepath.Clean(dirPath))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return "", errors.New("указанный путь не существует или не является папкой")
	}

	if _, err := os.Lstat(filepath.Join(absDir, s.markerName)); err == nil {
		return "", errors.New("в этой папке уже есть маркер привязки. Выберите другую папку или восстановите исходный профиль")
	} else if !os.IsNotExist(err) {
		return "", err
	}
	if strings.TrimSpace(usbSubdir) == "" {
		usbSubdir = ".usb_sync_data"
	}

	// Создаём целевую папку на самой флешке, если её ещё нет
	if strings.TrimSpace(usbRoot) != "" {
		fullUSBDir := filepath.Join(usbRoot, usbSubdir)
		if err := os.MkdirAll(fullUSBDir, 0o700); err != nil {
			return "", fmt.Errorf("не удалось создать папку на флешке: %w", err)
		}
	}

	idBytes := make([]byte, 16)
	if _, err := rand.Read(idBytes); err != nil {
		return "", err
	}
	folderID := hex.EncodeToString(idBytes)
	if setup != nil {
		if err := setup(folderID); err != nil {
			return "", err
		}
	}

	markerPath := filepath.Join(absDir, s.markerName)
	payload := markerPayload{
		FolderID:        folderID,
		USBTargetSubdir: usbSubdir,
	}
	if err := writeEncryptedSignedMarker(ctx, markerPath, payload, s.encKey, s.macKey); err != nil {
		return "", err
	}

	if err := os.MkdirAll(filepath.Dir(s.configPath), 0o700); err != nil {
		_ = os.Remove(markerPath)
		return "", err
	}

	st := persistedFolderState{
		FolderID:        folderID,
		LastPath:        absDir,
		USBTargetSubdir: usbSubdir,
		Locked:          true,
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		_ = os.Remove(markerPath)
		return "", err
	}

	if err := writeFileAtomic(ctx, s.configPath, data, 0o600); err != nil {
		_ = os.Remove(markerPath)
		return "", err
	}

	s.folderID = folderID
	s.lastPath = absDir
	s.usbTargetSubdir = usbSubdir
	s.locked = true
	return folderID, nil
}

// ResolveUSBFolderPath возвращает актуальный путь к связанной папке на флешке (с учётом текущей буквы диска).
func (s *TrackedFolderStore) ResolveUSBFolderPath(usbRoot string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if !s.locked {
		return "", ErrFolderNotLocked
	}
	if strings.TrimSpace(usbRoot) == "" {
		return "", errors.New("корень флешки не передан")
	}
	subdir := s.usbTargetSubdir
	if subdir == "" {
		subdir = ".usb_sync_data"
	}
	return filepath.Join(usbRoot, subdir), nil
}

// VerifyFolder проверяет папку по зашифрованному и подписанному маркеру.
// Если папку переместили, обновляет LastPath атомарно, сохраняя FolderID и Locked.
func (s *TrackedFolderStore) VerifyFolder(ctx context.Context, dirPath string) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !s.locked || s.folderID == "" {
		return ErrFolderNotLocked
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	absDir, err := filepath.Abs(filepath.Clean(dirPath))
	if err != nil {
		return err
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return errors.New("папка недоступна или не является директорией")
	}

	gotPayload, err := readAndVerifyMarker(ctx, filepath.Join(absDir, s.markerName), s.encKey, s.macKey)
	if err != nil {
		return err
	}
	if gotPayload.FolderID != s.folderID || gotPayload.USBTargetSubdir != s.usbTargetSubdir {
		return ErrFolderMismatch
	}

	if s.lastPath != absDir {
		st := persistedFolderState{
			FolderID:        s.folderID,
			LastPath:        absDir,
			USBTargetSubdir: s.usbTargetSubdir,
			Locked:          true,
		}
		raw, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		if err := writeFileAtomic(ctx, s.configPath, raw, 0o600); err != nil {
			return err
		}
		s.lastPath = absDir
	}

	return nil
}

func deriveSubkeys(secret []byte) ([]byte, []byte, error) {
	r := hkdf.New(sha256.New, secret, nil, []byte("usb-sync-folder-marker-v1"))
	encKey := make([]byte, chacha20poly1305.KeySize)
	macKey := make([]byte, 32)
	if _, err := io.ReadFull(r, encKey); err != nil {
		return nil, nil, err
	}
	if _, err := io.ReadFull(r, macKey); err != nil {
		return nil, nil, err
	}
	return encKey, macKey, nil
}

func writeEncryptedSignedMarker(ctx context.Context, markerPath string, payload markerPayload, encKey, macKey []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	aead, err := chacha20poly1305.NewX(encKey)
	if err != nil {
		return err
	}

	plain, err := json.Marshal(payload)
	if err != nil {
		return err
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}

	ciphertext := aead.Seal(nil, nonce, plain, nil)
	blob := append(nonce, ciphertext...)

	mac := hmac.New(sha256.New, macKey)
	mac.Write(blob)
	sig := hex.EncodeToString(mac.Sum(nil))

	env := markerEnvelope{
		Version: markerVersion,
		Data:    base64.StdEncoding.EncodeToString(blob),
		Sig:     sig,
	}

	raw, err := json.MarshalIndent(env, "", "  ")
	if err != nil {
		return err
	}

	return writeFileAtomic(ctx, markerPath, raw, 0o600)
}

func readAndVerifyMarker(ctx context.Context, markerPath string, encKey, macKey []byte) (markerPayload, error) {
	if err := ctx.Err(); err != nil {
		return markerPayload{}, err
	}

	raw, err := os.ReadFile(markerPath)
	if err != nil {
		return markerPayload{}, fmt.Errorf("%w: %v", ErrMarkerInvalid, err)
	}

	var env markerEnvelope
	if err := json.Unmarshal(raw, &env); err != nil || env.Version != markerVersion {
		return markerPayload{}, ErrMarkerInvalid
	}

	blob, err := base64.StdEncoding.DecodeString(env.Data)
	if err != nil {
		return markerPayload{}, ErrMarkerInvalid
	}

	gotSig, err := hex.DecodeString(env.Sig)
	if err != nil {
		return markerPayload{}, ErrMarkerInvalid
	}

	mac := hmac.New(sha256.New, macKey)
	mac.Write(blob)
	expectedSig := mac.Sum(nil)

	if !hmac.Equal(gotSig, expectedSig) {
		return markerPayload{}, ErrMarkerInvalid
	}

	if err := ctx.Err(); err != nil {
		return markerPayload{}, err
	}

	aead, err := chacha20poly1305.NewX(encKey)
	if err != nil {
		return markerPayload{}, err
	}
	if len(blob) < aead.NonceSize() {
		return markerPayload{}, ErrMarkerInvalid
	}

	nonce, ciphertext := blob[:aead.NonceSize()], blob[aead.NonceSize():]
	plain, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return markerPayload{}, ErrMarkerInvalid
	}

	var payload markerPayload
	if err := json.Unmarshal(plain, &payload); err != nil || payload.FolderID == "" {
		return markerPayload{}, ErrMarkerInvalid
	}
	if payload.USBTargetSubdir == "" {
		payload.USBTargetSubdir = ".usb_sync_data"
	}

	return payload, nil
}

// writeFileAtomic безопасно записывает данные через временный файл, Sync и Rename
// с проверкой отмены context.Context.
func writeFileAtomic(ctx context.Context, targetPath string, data []byte, perm os.FileMode) error {
	if err := ctx.Err(); err != nil {
		return err
	}

	dir := filepath.Dir(targetPath)
	tmp, err := os.CreateTemp(dir, ".tmp-*")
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

	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, targetPath); err != nil {
		return err
	}

	cleanup = false
	return nil
}
