package main

import (
	"embed"
	"log"
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/application"

	"kue"
	"kue-desktop/internal/settings"
	"kue-desktop/services"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in the frontend/dist folder will be embedded into the binary and
// made available to the frontend.
// See https://pkg.go.dev/embed for more information.

//go:embed all:frontend/dist
var assets embed.FS

func init() {
	// Registered so the binding generator emits typed JS/TS APIs for the
	// events SearchService.Search streams (see services/search_service.go).
	application.RegisterEvent[*kue.Result](services.EventSearchResult)
	application.RegisterEvent[services.ProgressEvent](services.EventSearchProgress)
	application.RegisterEvent[services.DoneEvent](services.EventSearchDone)
}

func main() {

	repo, err := settings.NewRepository("kue")
	if err != nil {
		// Non-fatal: SearchService just won't remember Directory/Exclude
		// between runs.
		slog.Warn("failed to open settings repository; last-search values will not be remembered", "error", err)
	}

	app := application.New(application.Options{
		Name:        "kue",
		Description: "Search files with the kue library",
		Services: []application.Service{
			application.NewService(services.NewSearchService(repo)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:       "kue",
		Width:       1000,
		AlwaysOnTop: true,
		// Starts small enough to show just the search box; the frontend grows
		// the window (see App.tsx's windowExpanded effect) once the Settings
		// panel is opened or a search is in progress/has results.
		Height:                     100,
		Frameless:                  true,
		DefaultContextMenuDisabled: true,
		// The default (browser-native) context menu is disabled above, which
		// is what normally exposes "Inspect"; DevTools stays reachable via
		// the custom right-click menu's "Open DevTools" item (see App.tsx).
		DevToolsEnabled: true,
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(6, 7, 15),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
