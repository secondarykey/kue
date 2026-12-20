package main

import (
	"embed"
	"log"
	"log/slog"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"github.com/secondarykey/kue"
	"kue-desktop/internal/settings"
	"kue-desktop/services"
)

// Wails uses Go's `embed` package to embed the frontend files into the binary.
// Any files in the frontend/dist folder will be embedded into the binary and
// made available to the frontend.
// See https://pkg.go.dev/embed for more information.

//go:embed all:frontend/dist
var assets embed.FS

// The app version, from the version file next to this one (the single source
// of truth, propagated to the build assets by _cmd/build.go).
//
//go:embed version
var versionFile string

var (
	// Embedded with -ldflags -X by _cmd/build.go ldflags (build/<OS>/Taskfile.yml).
	// buildVersion and buildLabel are empty in a release build.
	buildVersion string // the next version; the version file's when empty
	buildLabel   string // appended after + (DEV / Local)
	buildCommit  string // the commit built; only logged
)

// displayVersion is the version shown in the UI and logs:
// 0.1.3+DEV (wails3 dev), 0.1.3+Local (build.go install) or 0.1.2 (release).
func displayVersion() string {
	v := strings.TrimSpace(versionFile)
	if buildVersion != "" {
		v = buildVersion
	}
	if buildLabel != "" {
		v += "+" + buildLabel
	}
	return v
}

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
	version := displayVersion()
	slog.Info("starting Kue", "version", version, "commit", buildCommit)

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

	// Initial main-window dimensions per Config.WindowSize ("" = "big").
	// Compact heights hug the search row at each control scale; keep the
	// table in sync with MainWindow.tsx's WINDOW_SIZES and the size-mode
	// CSS variables in style.css.
	width, height := 1000, 62
	switch cfg.WindowSize {
	case "middle":
		width, height = 760, 45
	case "small":
		// 39 is the practical Windows minimum window height; small mode's
		// control paddings are sized to fill it exactly.
		width, height = 560, 39
	}

	app := application.New(application.Options{
		Name:        "Kue",
		Description: "Search files with the kue library",
		Services: []application.Service{
			application.NewService(services.NewSearchService()),
			application.NewService(settingsSvc),
			application.NewService(services.NewOpenService(repo)),
			application.NewService(services.NewAppService(version)),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	mainWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		// Frameless, but still shown by Alt+Tab and the taskbar preview.
		Title:       "Kue " + version,
		Width:       width,
		AlwaysOnTop: cfg.AlwaysOnTop,
		// Starts at exactly the search row's height for the configured size
		// mode; the frontend grows the window once a search is in
		// progress/has results.
		Height:    height,
		Frameless: true,
		// Always created transparent (BackgroundType can't change at
		// runtime): whether the window actually looks transparent is up to
		// the CSS driven by Config.Transparent — an opaque page background
		// makes it indistinguishable from a solid window, so the settings
		// toggle applies instantly without recreating the window. See
		// App.tsx (data attributes on <html>) and style.css. The settings
		// window stays opaque. BackgroundColour is ignored for non-solid
		// background types.
		BackgroundType:             application.BackgroundTypeTransparent,
		DefaultContextMenuDisabled: true,
		// The default (browser-native) context menu is disabled above, which
		// is what normally exposes "Inspect"; DevTools stays reachable via
		// F12 (global keydown handler in App.tsx).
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
	// IME (TSF) context workaround; see services.EventWindowFocus.
	mainWin.OnWindowEvent(events.Windows.WindowSetFocus, func(_ *application.WindowEvent) {
		app.Event.Emit(services.EventWindowFocus)
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
