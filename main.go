package main

import (
	"embed"
	"log"

	"github.com/nokura-dev/goJPEGmini/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	svc := app.NewService()

	wailsApp := application.New(application.Options{
		Name:        "goJPEGmini",
		Description: "Offline perceptual JPEG optimizer powered by Jpegli and SSIMULACRA2",
		Services: []application.Service{
			application.NewService(svc),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	window := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "goJPEGmini",
		Width:            800,
		Height:           650,
		MinWidth:         760,
		MinHeight:        600,
		Frameless:        true,
		EnableFileDrop:   true,
		BackgroundColour: application.NewRGB(242, 246, 251),
		Mac: application.MacWindow{
			CornerType:   application.MacWindowCornerTypeRounded,
			CornerRadius: 14,
		},
		URL: "/",
	})

	svc.Attach(wailsApp, window)

	// OS file drop delivers real filesystem paths to the frontend.
	window.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		files := e.Context().DroppedFiles()
		if len(files) > 0 {
			wailsApp.Event.Emit("files:dropped", files)
		}
	})

	// Closing the window during processing cancels immediately without confirmation.
	window.OnWindowEvent(events.Common.WindowClosing, func(e *application.WindowEvent) {
		svc.CancelProcessing()
	})

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
