package main

import (
	"context"
	"embed"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var frontend embed.FS

func (o *offline) assets() http.Handler {
	// Wails 在 WebView 内分发资源，不启动外部 HTTP 服务。
	mux := http.NewServeMux()
	mux.Handle("GET /api/scenarios", scenarioHandler(samples))
	o.routes(mux)
	mux.Handle("GET /", application.BundledAssetFileServer(frontend))
	return mux
}

func main() {
	// Launch Services may supply process and AppKit switches to a GUI launch.
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-psn_") && !strings.HasPrefix(os.Args[1], "-NS") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		code := runCLI(ctx, os.Args[1:], os.Stdout)
		stop()
		os.Exit(code)
	}
	tasks := newOffline()
	app := application.New(application.Options{
		Name:         "UI Compare",
		Assets:       application.AssetOptions{Handler: tasks.assets(), DisableLogging: true},
		OnShutdown:   tasks.shutdown,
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
