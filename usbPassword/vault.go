package usbpassword

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"
)

const (
	magicHeader = "USBV"
	saltSize    = 16

	// Параметры Argon2id: подбираются под баланс безопасности и скорости на ПК
	argonTime    = 3
	argonMemory  = 64 * 1024 // 64 MiB
	argonThreads = 4
	keyLen       = 32
)

var (
	ErrUSBNotConnected = errors.New("usb drive is not connected")
	ErrInvalidVault    = errors.New("invalid vault file format")
	ErrInvalidPassword = errors.New("invalid password or corrupted vault")
)

type VaultPayload struct {
	Initialized bool     `json:"initialized"`
	TrustedPCs  []string `json:"trusted_pcs,omitempty"`
}

func deriveKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, keyLen)
}

func CreateVault(password string, payload VaultPayload) ([]byte, error) {
	if password == "" {
		return nil, errors.New("password cannot be empty")
	}

	salt := make([]byte, saltSize)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, fmt.Errorf("failed to generate salt: %w", err)
	}

	key := deriveKey(password, salt)
	defer clearBytes(key)
	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("failed to init cipher: %w", err)
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("failed to generate nonce: %w", err)
	}

	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal payload: %w", err)
	}
	defer clearBytes(plain)

	ciphertext := aead.Seal(nil, nonce, plain, []byte(magicHeader))

	var out bytes.Buffer
	out.WriteString(magicHeader)
	out.Write(salt)
	out.Write(nonce)
	out.Write(ciphertext)

	return out.Bytes(), nil
}

func UnlockVault(blob []byte, password string) (*VaultPayload, error) {
	nonceSize := chacha20poly1305.NonceSizeX
	minLen := len(magicHeader) + saltSize + nonceSize + chacha20poly1305.Overhead
	if len(blob) < minLen {
		return nil, ErrInvalidVault
	}

	if string(blob[:len(magicHeader)]) != magicHeader {
		return nil, ErrInvalidVault
	}

	offset := len(magicHeader)
	salt := blob[offset : offset+saltSize]
	offset += saltSize

	nonce := blob[offset : offset+nonceSize]
	offset += nonceSize

	ciphertext := blob[offset:]

	key := deriveKey(password, salt)
	defer clearBytes(key)

	aead, err := chacha20poly1305.NewX(key)
	if err != nil {
		return nil, fmt.Errorf("failed to init cipher: %w", err)
	}

	plain, err := aead.Open(nil, nonce, ciphertext, []byte(magicHeader))
	if err != nil {
		return nil, ErrInvalidPassword
	}
	defer clearBytes(plain)

	var payload VaultPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, fmt.Errorf("failed to unmarshal payload: %w", err)
	}

	return &payload, nil
}

func clearBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
