//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsProfileSecret(t *testing.T) {
	t.Setenv("ROOTSECRET", "")
	dir := t.TempDir()
	first, err := loadProfileSecret(dir)
	if err != nil || len(first) != 32 {
		t.Fatal("key generation failed", err)
	}
	persisted, err := os.ReadFile(filepath.Join(dir, "marker.key"))
	if err != nil || bytes.Equal(persisted, first) {
		t.Fatal("unprotected marker key", err)
	}
	second, err := loadProfileSecret(dir)
	if err != nil || !bytes.Equal(first, second) {
		t.Fatal("key changed", err)
	}
	legacy := t.TempDir()
	if err := os.WriteFile(filepath.Join(legacy, "folder_lock.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadProfileSecret(legacy); err == nil {
		t.Fatal("overrode an existing binding")
	}
	t.Setenv("ROOTSECRET", "old-profile")
	key, err := loadProfileSecret(legacy)
	if err != nil || string(key) != "old-profile" {
		t.Fatal("legacy profile unavailable", err)
	}
}
