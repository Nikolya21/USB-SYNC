//go:build windows || integration

package main

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"

	pcModel "usb-sync/pcStorage"
	usbvault "usb-sync/usbVault"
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
	volume        medium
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

func (a *App) evaluateUSBAuthState(device medium) USBAuthState {
	if device.Multiple {
		return USBAuthState{Connected: true, Status: "error", Error: "Подключено несколько USB-томов. Оставьте только накопитель проекта."}
	}
	usbRoot := device.Root
	if usbRoot == "" {
		return USBAuthState{Status: "disconnected"}
	}
	if device.Status == "invalid" {
		return USBAuthState{Connected: true, Status: "error", DriveRoot: usbRoot, Error: "Том или реестр ПК недоступен. Проверьте устройство."}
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

	if device.Status == "new" {
		return USBAuthState{
			Connected: true,
			Status:    "uninitialized", volume: device,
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
	if hdr != device.Header {
		return USBAuthState{Connected: true, Status: "error", Error: "Содержимое реестра изменилось. Подключите накопитель заново."}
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
			Status:    "password_required", volume: device,
			PCModel:   modelName,
			DriveRoot: usbRoot,
		}
	}

	items := make([]RegisteredPCItem, 0, len(records))
	for i, r := range records {
		folder := ""
		if r.HWID == pc.RawFingerprint {
			folder = a.currentTrackedFolderPath()
		}
		model := r.Model
		if model == "" {
			model = "Неизвестный ПК"
		}
		items = append(items, RegisteredPCItem{
			Index:      i,
			Model:      model,
			HWID:       hex.EncodeToString(r.HWID[:]),
			FolderPath: folder,
			IsCurrent:  r.HWID == pc.RawFingerprint,
		})
	}

	return USBAuthState{
		vaultSalt: hdr.Salt, volume: device,
		Connected:     true,
		Status:        "authorized",
		Authorized:    true,
		PCModel:       modelName,
		DriveRoot:     usbRoot,
		RegisteredPCs: items,
	}
}

func (a *App) InitVaultPassword(password string) error  { return a.register(password, true) }
func (a *App) AuthorizeCurrentPC(password string) error { return a.register(password, false) }

func (a *App) register(password string, create bool) error {
	if strings.TrimSpace(password) == "" {
		return errors.New("пароль не может быть пустым")
	}
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	state := a.GetUSBAuthState()
	if !a.usbConnected.Load() || a.probe == nil || state.DriveRoot == "" || a.probe() != state.volume {
		return ErrUSBDisconnected
	}
	if create && state.Status != "uninitialized" {
		return usbvault.ErrAlreadyInitialized
	}
	if !create && state.Status != "password_required" {
		return ErrPCNotAuthorized
	}
	a.mu.Lock()
	if a.busy {
		a.mu.Unlock()
		return ErrOperationBusy
	}
	a.busy = true
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.busy = false; a.mu.Unlock() }()
	pc, err := a.ensureCurrentPC()
	if err != nil {
		return err
	}
	path := filepath.Join(state.DriveRoot, usbvault.VaultFileName)
	rec := usbvault.PCRecord{HWID: pc.RawFingerprint, Model: formatPCModel(pc)}
	if create {
		if _, err := os.Lstat(filepath.Join(state.DriveRoot, defaultUSBDataDir)); err == nil {
			return errors.New("на USB уже есть папка проекта без реестра. Сохраните данные и восстановите исходный реестр")
		} else if !os.IsNotExist(err) {
			return err
		}
		err = usbvault.InitializeWithPC(path, password, rec)
	} else {
		err = usbvault.RegisterPC(path, password, rec)
	}
	if err != nil {
		return err
	}
	a.media = a.probe()
	next := a.evaluateUSBAuthState(a.media)
	a.mu.Lock()
	a.authState = next
	a.mu.Unlock()
	a.usbConnected.Store(next.Connected && !a.media.Multiple)
	if a.notify != nil {
		a.notify(next)
	}
	if !next.Authorized {
		return ErrUSBDisconnected
	}
	return nil
}

func formatPCModel(pc *pcModel.PCInfo) string {
	return strings.TrimSpace(pc.Manufacturer + " " + pc.ProductName)
}
