//go:build windows

package main

import (
	"context"
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"

	"usb-sync/folders"
)

//go:embed all:frontend/dist
var assets embed.FS

const folderMarkerFileName = ".usb_sync_folder.json"

var embeddedRootSecret string

func main() {
	cfgDir, err := os.UserConfigDir()
	if err != nil {
		log.Fatalf("не удалось получить директорию конфигурации: %v", err)
	}

	secretStr := embeddedRootSecret
	if secretStr == "" {
		secretStr, _ = os.LookupEnv("ROOTSECRET")
	}
	if secretStr == "" {
		log.Fatal("не задана переменная окружения ROOTSECRET")
	}
	rootSecret := []byte(secretStr)

	folderStore, err := folders.NewTrackedFolderStore(
		rootSecret,
		filepath.Join(cfgDir, "USB-SYNC", "folder_lock.json"),
		folderMarkerFileName,
	)
	if err != nil {
		log.Fatalf("ошибка инициализации TrackedFolderStore: %v", err)
	}

	app := NewApp(folderStore)

	err = wails.Run(&options.App{
		Title:  "USB-SYNC",
		Width:  900,
		Height: 600,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup: func(ctx context.Context) {
			app.OnStartup(ctx)
		},
		OnShutdown: func(ctx context.Context) {
			app.OnShutdown(ctx)
		},
		Bind: []interface{}{
			app,
		},
	})
	if err != nil {
		log.Fatalf("ошибка запуска Wails: %v", err)
	}
}
