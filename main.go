//go:build windows

package main

import (
	"context"
	"embed"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"usb-sync/folders"
)

//go:embed all:frontend/dist
var assets embed.FS

var embeddedRootSecret string

func main() {
	if len(os.Args) > 1 && os.Args[1] == "--self-test" {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		exe, err := os.Executable()
		if err == nil {
			err = selfCheck(ctx, filepath.Join(filepath.Dir(exe), "sync-core.exe"))
		}
		cancel()
		if len(os.Args) < 3 || os.Args[2] != "--quiet" {
			title, _ := windows.UTF16PtrFromString("USB Sync · Самопроверка")
			result := "Проверка пройдена. Подтверждены первая копия, загрузка на второй ПК, встречные изменения, пустая папка и обнаружение конфликта. Рабочие данные не затронуты."
			icon := uint32(windows.MB_ICONINFORMATION)
			if err != nil {
				result = "Проверка не пройдена. " + err.Error()
				icon = windows.MB_ICONERROR
			}
			message, _ := windows.UTF16PtrFromString(result)
			_, _ = windows.MessageBox(0, message, title, icon)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}

	if err := run(); err != nil {
		startupFailure(err)
		os.Exit(1)
	}
}

func run() error {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		return fmt.Errorf("не удалось получить директорию конфигурации: %v", err)
	}

	rootSecret, err := loadProfileSecret(filepath.Join(cfgDir, "USB-SYNC"))
	if err != nil {
		return err
	}

	folderStore, err := folders.NewTrackedFolderStore(
		rootSecret,
		filepath.Join(cfgDir, "USB-SYNC", "folder_lock.json"),
		folderMarkerFileName,
	)
	if err != nil {
		return fmt.Errorf("ошибка инициализации TrackedFolderStore: %v", err)
	}

	app := NewApp(folderStore)

	err = wails.Run(&options.App{
		Title:    "USB-SYNC",
		MinWidth: 650, MinHeight: 530,
		OnBeforeClose:      app.preventClose,
		SingleInstanceLock: &options.SingleInstanceLock{UniqueId: "usb-sync-b36f298f-5624-4d71-9ec0-e458f5a00c43", OnSecondInstanceLaunch: func(options.SecondInstanceData) {}},
		Width:              900,
		Height:             600,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup: func(ctx context.Context) {
			app.onStartup(ctx)
		},
		OnShutdown: func(ctx context.Context) {
			app.onShutdown(ctx)
		},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		return fmt.Errorf("ошибка запуска Wails: %v", err)
	}
	return nil
}
