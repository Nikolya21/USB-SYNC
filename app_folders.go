//go:build windows || integration

package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	pcModel "usb-sync/pcStorage"
	syncengine "usb-sync/syncEngine"
	usbvault "usb-sync/usbVault"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const folderMarkerFileName = ".usb_sync_folder.json"

const defaultUSBDataDir = ".usb_sync_data"

type FolderLinkInfo struct {
	Recovery      bool   `json:"recovery"`
	Blocked       string `json:"blocked,omitempty"`
	FirstDownload bool   `json:"first_download"`
	Locked        bool   `json:"locked"`
	LocalPath     string `json:"local_path,omitempty"`
	USBFolderPath string `json:"usb_folder_path,omitempty"`
	NeedsBase     bool   `json:"needs_base"`
	MetadataOnly  bool   `json:"metadata_only"`
}

// Случайная соль текущего хранилища стабильна при смене буквы диска.
// Отдельный каталог для каждой пары «хранилище USB — локальная папка».
func baseManifestPath(header usbvault.Header, folderID string) (string, error) {
	cfg, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cfg, "USB-SYNC", "bases", fmt.Sprintf("%x", header.Salt), folderID, "base_manifest.bin"), nil
}

func (a *App) GetFolderLinkInfo() FolderLinkInfo {
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return FolderLinkInfo{Locked: false}
	}

	info := FolderLinkInfo{
		Locked:    true,
		LocalPath: a.folderStore.LastPath(),
	}
	if usbRoot := a.GetUSBAuthState().DriveRoot; usbRoot != "" {
		if usbPath, err := a.folderStore.ResolveUSBFolderPath(usbRoot); err == nil {
			info.USBFolderPath = usbPath
			if header, err := a.authorizedVault(usbRoot); err == nil {
				if path, err := baseManifestPath(header, a.folderStore.FolderID()); err == nil {
					paths := syncengine.Paths{Local: info.LocalPath, USB: usbPath, Base: path}
					if err := checkVaultBinding(path); err != nil {
						info.Blocked = err.Error()
						return info
					}
					info.Recovery = paths.CanRecover()
					if !info.Recovery {
						if err := paths.Check(); err != nil {
							info.Blocked = err.Error()
							return info
						}
						base, err := syncengine.LoadBaseManifest(path)
						info.NeedsBase = errors.Is(err, syncengine.ErrBaseManifestNotFound)
						if err != nil && !info.NeedsBase {
							info.Blocked = err.Error()
						}
						info.FirstDownload = err == nil && base.Revision == 0
					}
				}
			}
			if remote, err := syncengine.LoadManifest(filepath.Join(usbPath, syncengine.ManifestFileName)); err == nil {
				info.MetadataOnly = remote.MetadataOnly
			}
		}
	}
	return info
}

// SelectAndLockFolder открывает диалог выбора папки на ПК, фиксирует её маркером
// и привязывает к папке данных на подключённой флешке.
func (a *App) SelectAndLockFolder() (FolderLinkInfo, error) {
	if a.folderStore == nil {
		return FolderLinkInfo{}, errors.New("folderStore не инициализирован")
	}
	ctx, finish, err := a.beginUSBTask()
	if err != nil {
		return FolderLinkInfo{}, err
	}
	defer finish()

	usbRoot := a.GetUSBAuthState().DriveRoot
	if usbRoot == "" {
		return FolderLinkInfo{}, ErrUSBDisconnected
	}

	locked := a.folderStore.IsLocked()
	selectedDir := a.folderStore.LastPath()
	usbDir := filepath.Join(usbRoot, defaultUSBDataDir)
	if locked {
		if err := a.folderStore.VerifyFolder(ctx, selectedDir); err != nil {
			return FolderLinkInfo{}, err
		}
		usbDir, err = a.folderStore.ResolveUSBFolderPath(usbRoot)
		if err != nil {
			return FolderLinkInfo{}, err
		}
	} else {
		if a.chooseFolder != nil {
			selectedDir, err = a.chooseFolder()
		} else {
			selectedDir, err = runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
				Title: "Выберите папку на ПК для отслеживания и синхронизации с флешкой",
			})
		}
		if err != nil {
			return FolderLinkInfo{}, err
		}
		if selectedDir == "" {
			return FolderLinkInfo{}, errors.New("выбор папки отменён")
		}
	}

	header, err := a.authorizedVault(usbRoot)
	if err != nil {
		return FolderLinkInfo{}, err
	}

	if same, err := filepath.Rel(usbRoot, selectedDir); err == nil && filepath.IsLocal(same) {
		return FolderLinkInfo{}, errors.New("выберите локальную папку за пределами USB")
	}
	setup := func(folderID string) error {
		basePath, err := baseManifestPath(header, folderID)
		if err != nil {
			return err
		}
		if err := checkVaultBinding(basePath); err != nil {
			return err
		}
		if _, err := a.authorizedVault(usbRoot); err != nil {
			return err
		}
		paths := syncengine.Paths{Local: selectedDir, USB: usbDir, Base: basePath}
		if err := paths.Check(); err != nil {
			return err
		}
		if err := syncengine.InitializeBaseManifest(ctx, selectedDir, usbDir, basePath); err != nil {
			return err
		}
		_, err = a.authorizedVault(usbRoot)
		return err
	}
	if locked {
		err = setup(a.folderStore.FolderID())
	} else {
		_, err = a.folderStore.LockInitialFolderWithSetup(ctx, selectedDir, usbRoot, defaultUSBDataDir, setup)
	}
	if err != nil {
		return FolderLinkInfo{}, err
	}

	return a.GetFolderLinkInfo(), nil
}

func (a *App) getCurrentPC() *pcModel.PCInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.currentPC
}

func (a *App) ensureCurrentPC() (*pcModel.PCInfo, error) {
	if pc := a.getCurrentPC(); pc != nil {
		return pc, nil
	}
	collected, err := collectPCInfo()
	if err != nil {
		return nil, fmt.Errorf("не удалось определить HWID ПК: %w", err)
	}
	a.mu.Lock()
	a.currentPC = collected
	a.mu.Unlock()
	return collected, nil
}

func (a *App) currentTrackedFolderPath() string {
	if a.folderStore == nil || !a.folderStore.IsLocked() {
		return ""
	}
	return a.folderStore.LastPath()
}

// One local folder belongs to a single vault. A different USB must not
// silently acquire the user's workspace when the drive letter is reused.
func checkVaultBinding(base string) error {
	folder := filepath.Dir(base)
	vault := filepath.Dir(folder)
	root := filepath.Dir(vault)
	dirs, err := os.ReadDir(root)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, d := range dirs {
		if !d.IsDir() || d.Name() == filepath.Base(vault) {
			continue
		}
		other := filepath.Join(root, d.Name(), filepath.Base(folder))
		if _, err := os.Lstat(other); err == nil {
			return errors.New("эта папка уже связана с другим USB. Подключите исходный накопитель")
		} else if !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
