package main

import (
	"embed"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed frontend/dist/index.html frontend/dist/app.js frontend/dist/app.css
var frontend embed.FS

func assets() http.Handler {
	// Wails 在 WebView 内分发资源，不启动外部 HTTP 服务。
	mux := http.NewServeMux()
	mux.Handle("GET /api/scenarios", scenarioHandler(samples))
	mux.Handle("GET /", application.BundledAssetFileServer(frontend))
	return mux
}

func main() {
	app := application.New(application.Options{
		Name:         "UI Compare",
		Assets:       application.AssetOptions{Handler: assets(), DisableLogging: true},
		Mac:          application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		ErrorHandler: reportError,
	})
	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "UI Compare",
		Width: 1060, Height: 720, MinWidth: 760, MinHeight: 560,
		BackgroundColour: application.NewRGB(246, 247, 249),
		URL:              "/",
	})
	if err := app.Run(); err != nil {
		reportError(err)
		log.Fatal("UI Compare 启动失败")
	}
}
