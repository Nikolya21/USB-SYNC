//go:build windows

package main

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	pcModel "usb-sync/pcStorage"
	usbvault "usb-sync/usbVault"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const usbAuthEventName = "usb:auth_status"

type RegisteredPCItem struct {
	Index      int    `json:"index"`
	Model      string `json:"model"`
	HWID       string `json:"hwid"`
	FolderPath string `json:"folder_path"`
	IsCurrent  bool   `json:"is_current"`
}

type USBAuthState struct {
	vaultSalt     [16]byte
	Connected     bool               `json:"connected"`
	Status        string             `json:"status"` // "disconnected", "uninitialized", "password_required", "authorized", "error"
	Authorized    bool               `json:"authorized"`
	PCModel       string             `json:"pc_model,omitempty"`
	DriveRoot     string             `json:"drive_root,omitempty"`
	RegisteredPCs []RegisteredPCItem `json:"registered_pcs,omitempty"`
	Error         string             `json:"error,omitempty"`
}

func (a *App) GetUSBAuthState() USBAuthState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.authState
}

func (a *App) refreshUSBAuthState(connected bool) {
	state := a.evaluateUSBAuthState(connected)

	a.mu.Lock()
	a.authState = state
	a.mu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, usbAuthEventName, state)
	}
}

func (a *App) evaluateUSBAuthState(connected bool) USBAuthState {
	if !connected {
		return USBAuthState{
			Connected: false,
			Status:    "disconnected",
		}
	}

	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return USBAuthState{
			Connected: false,
			Status:    "disconnected",
		}
	}

	pc, err := a.ensureCurrentPC()
	if err != nil {
		return USBAuthState{
			Connected: true,
			Status:    "error",
			DriveRoot: usbRoot,
			Error:     err.Error(),
		}
	}

	modelName := formatPCModel(pc)
	vaultPath := filepath.Join(usbRoot, usbvault.VaultFileName)

	if _, err := os.Stat(vaultPath); errors.Is(err, os.ErrNotExist) {
		return USBAuthState{
			Connected: true,
			Status:    "uninitialized",
			PCModel:   modelName,
			DriveRoot: usbRoot,
		}
	}

	hdr, records, err := usbvault.LoadAllRecords(vaultPath)
	if err != nil {
		return USBAuthState{
			Connected: true,
			Status:    "error",
			PCModel:   modelName,
			DriveRoot: usbRoot,
			Error:     err.Error(),
		}
	}
	if hdr.Status == usbvault.StatusUninitialized {
		return USBAuthState{
			Connected: true,
			Status:    "uninitialized",
			PCModel:   modelName,
			DriveRoot: usbRoot,
		}
	}

	foundIdx := -1
	for i := range records {
		if records[i].HWID == pc.RawFingerprint {
			foundIdx = i
			break
		}
	}

	if foundIdx == -1 {
		return USBAuthState{
			Connected: true,
			Status:    "password_required",
			PCModel:   modelName,
			DriveRoot: usbRoot,
		}
	}

	if currentFolder := a.currentTrackedFolderPath(); currentFolder != "" && currentFolder != records[foundIdx].FolderPath {
		if updateErr := usbvault.UpdatePCFolderPath(vaultPath, foundIdx, currentFolder); updateErr == nil {
			records[foundIdx].FolderPath = currentFolder
		}
	}

	items := make([]RegisteredPCItem, 0, len(records))
	for i, r := range records {
		model := r.Model
		if model == "" {
			model = "Неизвестный ПК"
		}
		items = append(items, RegisteredPCItem{
			Index:      i,
			Model:      model,
			HWID:       hex.EncodeToString(r.HWID[:]),
			FolderPath: r.FolderPath,
			IsCurrent:  r.HWID == pc.RawFingerprint,
		})
	}

	return USBAuthState{
		vaultSalt:     hdr.Salt,
		Connected:     true,
		Status:        "authorized",
		Authorized:    true,
		PCModel:       modelName,
		DriveRoot:     usbRoot,
		RegisteredPCs: items,
	}
}

// InitVaultPassword создаёт 42-байтовый заголовок ленты с мастер-паролем и регистрирует первый ПК.
func (a *App) InitVaultPassword(password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль не может быть пустым")
	}
	if !a.usbConnected.Load() {
		return ErrUSBDisconnected
	}

	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return ErrUSBDisconnected
	}

	pc, err := a.ensureCurrentPC()
	if err != nil {
		return err
	}

	vaultPath := filepath.Join(usbRoot, usbvault.VaultFileName)
	if err := usbvault.InitTape(vaultPath, password); err != nil {
		return err
	}

	rec := usbvault.PCRecord{
		HWID:       pc.RawFingerprint,
		Model:      formatPCModel(pc),
		FolderPath: a.currentTrackedFolderPath(),
	}
	if err := usbvault.RegisterPC(vaultPath, password, rec); err != nil {
		return err
	}

	a.refreshUSBAuthState(true)
	return nil
}

// AuthorizeCurrentPC регистрирует незнакомый ПК в ленте после проверки мастер-пароля.
func (a *App) AuthorizeCurrentPC(password string) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль не может быть пустым")
	}
	if !a.usbConnected.Load() {
		return ErrUSBDisconnected
	}

	usbRoot, ok := findRemovableDriveRoot()
	if !ok {
		return ErrUSBDisconnected
	}

	pc, err := a.ensureCurrentPC()
	if err != nil {
		return err
	}

	vaultPath := filepath.Join(usbRoot, usbvault.VaultFileName)
	rec := usbvault.PCRecord{
		HWID:       pc.RawFingerprint,
		Model:      formatPCModel(pc),
		FolderPath: a.currentTrackedFolderPath(),
	}

	if err := usbvault.RegisterPC(vaultPath, password, rec); err != nil {
		return err
	}

	a.refreshUSBAuthState(true)
	return nil
}

func formatPCModel(pc *pcModel.PCInfo) string {
	return strings.TrimSpace(pc.Manufacturer + " " + pc.ProductName)
}
