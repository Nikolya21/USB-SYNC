package usbVault

import (
	"crypto/rand"
	"crypto/subtle"
	"io"

	"golang.org/x/crypto/argon2"
)

const (
	argonTime    = 3
	argonMemory  = 64 * 1024 // 64 MiB
	argonThreads = 4
	passHashLen  = 16
)

func generateSalt() ([16]byte, error) {
	var salt [16]byte
	_, err := io.ReadFull(rand.Reader, salt[:])
	return salt, err
}

func derivePassHash(password string, salt []byte) [16]byte {
	raw := argon2.IDKey([]byte(password), salt, argonTime, argonMemory, argonThreads, passHashLen)
	var out [16]byte
	copy(out[:], raw)
	for i := range raw {
		raw[i] = 0
	}
	return out
}

// VerifyPassword проверяет мастер-пароль по данным из 42-байтового заголовка.
func VerifyPassword(hdr Header, password string) bool {
	if hdr.Status != StatusInitialized {
		return false
	}
	candidate := derivePassHash(password, hdr.Salt[:])
	return subtle.ConstantTimeCompare(hdr.PassHash[:], candidate[:]) == 1
}
