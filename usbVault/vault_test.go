package usbVault

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitAndVerifyPassword(t *testing.T) {
	dir := t.TempDir()
	vaultPath := filepath.Join(dir, VaultFileName)
	password := "MasterSecret2026!"

	if err := InitTape(vaultPath, ""); err == nil {
		t.Fatal("ожидалась ошибка при пустом пароле")
	}

	if err := InitTape(vaultPath, password); err != nil {
		t.Fatalf("ошибка InitTape: %v", err)
	}

	hdr, err := ReadHeader(vaultPath)
	if err != nil {
		t.Fatalf("ошибка ReadHeader: %v", err)
	}
	if hdr.Status != StatusInitialized {
		t.Fatalf("ожидался статус %d, получен %d", StatusInitialized, hdr.Status)
	}
	if hdr.PCCount != 0 {
		t.Fatalf("ожидался PCCount = 0, получен %d", hdr.PCCount)
	}

	if !VerifyPassword(hdr, password) {
		t.Fatal("верный пароль не прошёл проверку")
	}
	if VerifyPassword(hdr, "WrongPassword") {
		t.Fatal("неверный пароль не должен проходить проверку")
	}
}

func TestRegisterFindUpdateAndDeletePC(t *testing.T) {
	dir := t.TempDir()
	vaultPath := filepath.Join(dir, VaultFileName)
	password := "StrongPass#1"

	if err := InitTape(vaultPath, password); err != nil {
		t.Fatalf("InitTape: %v", err)
	}

	pc0 := PCRecord{
		HWID:       [16]byte{1, 2, 3, 4},
		Model:      "ASUS ROG Strix",
		FolderPath: `C:\Users\Nikola\Sync`,
	}
	pc1 := PCRecord{
		HWID:       [16]byte{5, 6, 7, 8},
		Model:      "Dell XPS 15",
		FolderPath: `D:\Work\Project`,
	}
	pc2 := PCRecord{
		HWID:       [16]byte{9, 10, 11, 12},
		Model:      "Lenovo ThinkPad",
		FolderPath: `C:\Docs`,
	}

	// Регистрация с неверным паролем должна отклоняться
	if err := RegisterPC(vaultPath, "bad-pass", pc0); err != ErrInvalidPassword {
		t.Fatalf("ожидалась ошибка ErrInvalidPassword, получено: %v", err)
	}

	for _, rec := range []PCRecord{pc0, pc1, pc2} {
		if err := RegisterPC(vaultPath, password, rec); err != nil {
			t.Fatalf("RegisterPC(%s): %v", rec.Model, err)
		}
	}

	// Повторная регистрация того же HWID запрещена
	if err := RegisterPC(vaultPath, password, pc1); err != ErrPCAlreadyExists {
		t.Fatalf("ожидалась ErrPCAlreadyExists, получено: %v", err)
	}

	// Проверяем точечное чтение по формуле 42 + n * 192
	gotRec1, err := ReadRecordAt(vaultPath, 1)
	if err != nil {
		t.Fatalf("ReadRecordAt(1): %v", err)
	}
	if gotRec1.Model != pc1.Model || gotRec1.FolderPath != pc1.FolderPath {
		t.Fatalf("несовпадение записи: %+v != %+v", gotRec1, pc1)
	}

	// Поиск по HWID
	found, idx, err := FindPCByHWID(vaultPath, pc2.HWID)
	if err != nil || found == nil || idx != 2 {
		t.Fatalf("FindPCByHWID: found=%v idx=%d err=%v", found, idx, err)
	}

	// Обновление пути отслеживаемой папки
	newPath := `E:\MovedSyncFolder`
	if err := UpdatePCFolderPath(vaultPath, 1, newPath); err != nil {
		t.Fatalf("UpdatePCFolderPath: %v", err)
	}
	updated, err := ReadRecordAt(vaultPath, 1)
	if err != nil || updated.FolderPath != newPath {
		t.Fatalf("путь не обновился: got=%q err=%v", updated.FolderPath, err)
	}

	// Удаление средней записи (index 0) через swap-remove -> pc2 встаёт на место 0
	if err := DeletePCAt(vaultPath, 0); err != nil {
		t.Fatalf("DeletePCAt(0): %v", err)
	}

	hdr, all, err := LoadAllRecords(vaultPath)
	if err != nil {
		t.Fatalf("LoadAllRecords после удаления: %v", err)
	}
	if hdr.PCCount != 2 || len(all) != 2 {
		t.Fatalf("ожидалось 2 записи, получено %d", hdr.PCCount)
	}
	if all[0].HWID != pc2.HWID {
		t.Fatalf("ожидался swap-remove с переносом pc2 на индекс 0, получено: %+v", all[0])
	}
}

func TestUTF8TruncationAndCorruptedHeader(t *testing.T) {
	dir := t.TempDir()
	vaultPath := filepath.Join(dir, VaultFileName)

	// Длинная кириллическая строка > 48 байт не должна ломать UTF-8
	longModel := strings.Repeat("НоутбукПлюс", 10)
	rec := PCRecord{
		HWID:       [16]byte{0xAA},
		Model:      longModel,
		FolderPath: `C:\Папка`,
	}
	raw := marshalRecord(rec)
	decoded := unmarshalRecord(raw)
	if len(decoded.Model) > modelSize {
		t.Fatalf("длина модели превысила %d байт: %d", modelSize, len(decoded.Model))
	}

	// Проверка реакции на битый файл
	if err := os.WriteFile(vaultPath, []byte("BAD!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadHeader(vaultPath); err != ErrInvalidHeader {
		t.Fatalf("ожидалась ErrInvalidHeader, получено: %v", err)
	}

	var zeroBuf [HeaderSize]byte
	if err := os.WriteFile(vaultPath, zeroBuf[:], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadAllRecords(vaultPath); err != ErrInvalidHeader {
		t.Fatalf("ожидалась ErrInvalidHeader для нулевого файла, получено: %v", err)
	}

	// Проверка некорректного размера ленты
	if err := os.Remove(vaultPath); err != nil {
		t.Fatal(err)
	}
	if err := InitTape(vaultPath, "12345"); err != nil {
		t.Fatal(err)
	}
	f, _ := os.OpenFile(vaultPath, os.O_APPEND|os.O_WRONLY, 0o600)
	_, _ = f.Write(bytes.Repeat([]byte{0xFF}, 10))
	_ = f.Close()

	if _, _, err := LoadAllRecords(vaultPath); err != ErrCorruptedTape {
		t.Fatalf("ожидалась ErrCorruptedTape, получено: %v", err)
	}
}

func BenchmarkFindPCByHWID_100PCs(b *testing.B) {
	dir := b.TempDir()
	vaultPath := filepath.Join(dir, VaultFileName)
	password := "BenchPass123"
	_ = InitTape(vaultPath, password)

	var targetHWID [16]byte
	for i := 0; i < 100; i++ {
		var hwid [16]byte
		hwid[0] = byte(i)
		hwid[1] = byte(i >> 8)
		if i == 99 {
			targetHWID = hwid
		}
		_ = RegisterPC(vaultPath, password, PCRecord{
			HWID:       hwid,
			Model:      "Workstation Pro",
			FolderPath: `C:\Users\Admin\Documents\Sync`,
		})
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rec, _, err := FindPCByHWID(vaultPath, targetHWID)
		if err != nil || rec == nil {
			b.Fatalf("ошибка поиска: %v", err)
		}
	}
}

func BenchmarkVerifyPasswordArgon2id(b *testing.B) {
	dir := b.TempDir()
	vaultPath := filepath.Join(dir, VaultFileName)
	password := "BenchPass123"
	_ = InitTape(vaultPath, password)
	hdr, _ := ReadHeader(vaultPath)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !VerifyPassword(hdr, password) {
			b.Fatal("пароль не подошёл")
		}
	}
}

func TestRepeatedInitializationLeavesRegistryIntact(t *testing.T) {
	path := filepath.Join(t.TempDir(), VaultFileName)
	pc := PCRecord{HWID: [16]byte{5}, Model: "PC1"}
	if err := InitializeWithPC(path, "password", pc); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := InitTape(path, "different"); err != ErrAlreadyInitialized {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("registry replaced", err)
	}
	h, records, err := LoadAllRecords(path)
	if err != nil || h.PCCount != 1 || records[0] != pc {
		t.Fatal(err)
	}
}
