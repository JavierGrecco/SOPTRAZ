package main

import (
	"embed"
	"log"

	"github.com/JavierGrecco/SOPTRAZ/desktop/internal/bindings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var frontendAssets embed.FS

func main() {
	app := application.New(application.Options{
		Name:        "SOPTRAZ Field",
		Description: "Diagnóstico, soporte y seguridad local para técnicos.",
		Services: []application.Service{
			application.NewService(bindings.NewPCCheckBinding()),
			application.NewService(bindings.NewProcessActivityBinding()),
			application.NewService(bindings.NewSystemActivityBinding()),
			application.NewService(bindings.NewActivityReviewBinding()),
			application.NewService(bindings.NewSecurityCenterBinding()),
			application.NewService(bindings.NewWindowsMaintenanceBinding()),
			application.NewService(bindings.NewCleanupBinding()),
			application.NewService(bindings.NewRescueReadinessBinding()),
			application.NewService(bindings.NewWindowsOfflineDiscoveryBinding()),
			application.NewService(bindings.NewWindowsMigrationPlanBinding()),
			application.NewService(bindings.NewDiskInventoryBinding()),
			application.NewService(bindings.NewUEFIBootBinding()),
			application.NewService(bindings.NewUSNJournalBinding()),
			application.NewService(bindings.NewLogFileBinding()),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(frontendAssets)},
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "SOPTRAZ Field", Width: 1440, Height: 920,
		BackgroundColour: application.NewRGB(246, 248, 251), URL: "/",
	})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
