package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	app := NewApp()
	err := wails.Run(&options.App{
		Title:            "ลูกพี่ก้อง",
		Width:            560,
		Height:           640,
		DisableResize:    true,
		BackgroundColour: &options.RGBA{R: 241, G: 245, B: 249, A: 255},
		AssetServer:      &assetserver.Options{Assets: assets},
		OnStartup:        app.startup,
		Bind:             []interface{}{app},
		ErrorFormatter:   formatError,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: "lukpeekong-installer-6f1d2c",
		},
		Windows: &windows.Options{
			Theme: windows.Light,
		},
	})
	if err != nil {
		log.Fatal(err)
	}
}
