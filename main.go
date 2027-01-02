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
	"ui-compare/internal/edge"
)

//go:embed all:frontend/dist
var frontend embed.FS

type desktop struct {
	offline *offline
	edge    *edge.Manager
	pairing *pairing
	live    *liveTasks
}

func newDesktop() *desktop {
	return newDesktopAt(maskDirectory())
}

func newDesktopAt(root string) *desktop {
	manager := edge.New()
	folders := newReportFolders(root)
	d := &desktop{offline: newOffline(), edge: manager, pairing: newPairing(folders), live: newLiveTasks(manager, folders)}
	current := &currentReport{}
	d.offline.current = current
	d.pairing.current = current
	d.live.current = current
	return d
}

func (d *desktop) shutdown() {
	d.live.shutdown()
	d.edge.Shutdown()
	d.offline.shutdown()
	d.pairing.shutdown()
}

func (d *desktop) assets() http.Handler {
	// Wails 在 WebView 内分发资源，不启动外部 HTTP 服务。
	mux := http.NewServeMux()
	mux.Handle("GET /api/scenarios", scenarioHandler(samples))
	d.offline.routes(mux)
	d.pairing.routes(mux)
	d.live.routes(mux)
	maskRoutes(mux)
	mux.HandleFunc("GET /api/edge", d.edgeRequest)
	mux.HandleFunc("POST /api/edge/{action}", d.edgeRequest)
	mux.Handle("GET /", application.BundledAssetFileServer(frontend))
	return mux
}

func main() {
	// Launch Services may supply process and AppKit switches to a GUI launch.
	desktopLaunch := len(os.Args) == 1 || len(os.Args) == 2 && os.Args[1] == "desktop"
	if !desktopLaunch && !strings.HasPrefix(os.Args[1], "-psn_") && !strings.HasPrefix(os.Args[1], "-NS") {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		code := runCLI(ctx, os.Args[1:], os.Stdout)
		stop()
		os.Exit(code)
	}
	options, window := newDesktop().options()
	app := application.New(options)
	app.Window.NewWithOptions(window)
	if err := app.Run(); err != nil {
		reportError(err)
		log.Fatal("UI Compare 启动失败")
	}
}

func (tasks *desktop) options() (application.Options, application.WebviewWindowOptions) {
	options := application.Options{
		Name:         "UI Compare",
		Assets:       application.AssetOptions{Handler: tasks.assets(), DisableLogging: true},
		OnShutdown:   tasks.shutdown,
		Mac:          application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		ErrorHandler: reportError,
	}
	window := application.WebviewWindowOptions{
		Title: "UI Compare",
		Width: 1060, Height: 720, MinWidth: 760, MinHeight: 560,
		BackgroundColour: application.NewRGB(246, 247, 249),
		URL:              "/",
	}
	return options, window
}
