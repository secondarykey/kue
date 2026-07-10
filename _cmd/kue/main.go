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
	// Registered so the binding generator emits a typed JS/TS API for the
	// event SettingsService emits when presets change (see
	// services/settings_service.go).
	application.RegisterEvent[settings.Store](services.EventSettingsChanged)
}

func main() {

	repo, err := settings.NewRepository("kue")
	if err != nil {
		// Non-fatal: SettingsService just won't remember search presets
		// (or app-wide Config) between runs.
		slog.Warn("failed to open settings repository; search presets will not be remembered", "error", err)
	}

	// cfg seeds the main window's AlwaysOnTop; SettingsService.currentConfig
	// duplicates this same "repo nil or Load fails -> DefaultConfig()"
	// fallback for its own use (e.g. the settings window and SaveConfig).
	cfg := settings.DefaultConfig()
	if repo != nil {
		if stored, err := repo.Load(); err == nil {
			cfg = stored.Config
		} else {
			slog.Warn("failed to load settings; using default Config", "error", err)
		}
	}

	settingsSvc := services.NewSettingsService(repo)

	app := application.New(application.Options{
		Name:        "kue",
		Description: "Search files with the kue library",
		Services: []application.Service{
			application.NewService(services.NewSearchService()),
			application.NewService(settingsSvc),
			application.NewService(services.NewOpenService(repo)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	mainWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:       "kue",
		Width:       1000,
		AlwaysOnTop: cfg.AlwaysOnTop,
		// Starts small enough to show just the search box; the frontend grows
		// the window (see App.tsx's windowExpanded effect) once the Settings
		// panel is opened or a search is in progress/has results.
		Height:    100,
		Frameless: true,
		// Acrylic (frosted-glass) window background (the settings window
		// stays opaque). The backdrop shows wherever the page's CSS is
		// transparent — App.tsx stamps data-window="main" on <html> and
		// style.css clears the background for that window only.
		// BackgroundColour is ignored for non-solid background types.
		BackgroundType: application.BackgroundTypeTranslucent,
		Windows: application.WindowsWindow{
			BackdropType: application.Acrylic,
		},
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
	settingsSvc.SetMainWindow(mainWin)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
