package services

import (
	"fmt"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"kue-desktop/internal/settings"
)

// EventSettingsChanged is emitted (payload: the updated settings.Store)
// whenever SavePreset or DeletePreset persists a change, so any open window
// (main or settings) can refresh its preset list.
const EventSettingsChanged = "settings:changed"

// EventWindowFocus is emitted (no payload) whenever one of the app's
// windows regains OS focus. WebView2 can lose the IME (TSF) context when a
// window is deactivated and reactivated, and refocusing the same element
// doesn't rebuild it, so App.tsx reacts by bouncing focus through a hidden
// input. Hooked via events.Windows.WindowSetFocus — Windows-specific on
// purpose: events.Common.WindowFocus never fires on Windows, and the other
// platforms don't have the bug. Emitted from main.go (main window) and
// OpenWindow (settings window).
const EventWindowFocus = "window:focus"

// SettingsService manages named search presets, app-wide Config, and the
// settings window used to edit them. It is the only place besides
// SearchService allowed to import both the kue-desktop settings package and
// Wails-specific code, per the "Wails dependency stays in _cmd/" convention.
type SettingsService struct {
	mu      sync.Mutex
	win     *application.WebviewWindow // open settings window, nil if not open
	mainWin *application.WebviewWindow // the app's main window, set via SetMainWindow

	// repo persists presets and Config between runs. May be nil (persistence
	// disabled) if the repository couldn't be created; see main.go.
	repo *settings.Repository
}

func NewSettingsService(repo *settings.Repository) *SettingsService {
	return &SettingsService{repo: repo}
}

// SetMainWindow records the app's main window so SaveConfig can apply
// Config changes (e.g. AlwaysOnTop) to it immediately. Called once from
// main.go after the main window is created (the window doesn't exist yet
// when NewSettingsService runs, since Services are registered before
// Window.NewWithOptions is called).
func (s *SettingsService) SetMainWindow(win *application.WebviewWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mainWin = win
}

// currentConfig returns the persisted Config, or settings.DefaultConfig() if
// persistence is disabled or nothing has been saved yet. It only reads the
// immutable repo (never s.mu-protected state), so it's safe to call with or
// without s.mu held — OpenWindow calls it while holding the lock.
func (s *SettingsService) currentConfig() settings.Config {
	if s.repo == nil {
		return settings.DefaultConfig()
	}
	store, err := s.repo.Load()
	if err != nil {
		return settings.DefaultConfig()
	}
	return store.Config
}

// Store returns the persisted presets, last-used preset name, and app-wide
// Config. If persistence is disabled or nothing has been saved yet, Presets
// is empty and Config is settings.DefaultConfig() (never a zero-value
// Config, which would look like AlwaysOnTop is off). Intended for the
// frontend to call once on startup.
func (s *SettingsService) Store() (settings.Store, error) {
	if s.repo == nil {
		return settings.Store{Config: settings.DefaultConfig()}, nil
	}
	return s.repo.Load()
}

// SaveConfig updates the app-wide Config: it applies AlwaysOnTop to the main
// window and the settings window (if open) immediately, then persists the
// change. Persistence is skipped (but the live window update still happens)
// if persistence is disabled.
func (s *SettingsService) SaveConfig(cfg settings.Config) error {
	s.mu.Lock()
	if s.mainWin != nil {
		s.mainWin.SetAlwaysOnTop(cfg.AlwaysOnTop)
	}
	if s.win != nil {
		s.win.SetAlwaysOnTop(cfg.AlwaysOnTop)
	}
	s.mu.Unlock()

	if s.repo == nil {
		return nil
	}

	store, err := s.repo.Load()
	if err != nil {
		return err
	}
	store.Config = cfg
	if err := s.repo.Save(store); err != nil {
		return err
	}
	s.emitChanged(store)
	return nil
}

// SavePreset adds or updates a preset and persists the result.
//
// If originalName is empty, p is added as a new preset; it's an error if a
// preset named p.Name already exists. If originalName is non-empty, the
// preset currently named originalName is replaced by p (supporting rename);
// it's an error if that preset doesn't exist, or if p.Name collides with a
// different existing preset. If the store's LastUsed pointed at
// originalName, it's updated to follow the rename.
//
// A no-op (returns nil without touching persistence) if persistence is
// disabled.
func (s *SettingsService) SavePreset(originalName string, p settings.Preset) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return fmt.Errorf("preset name must not be empty")
	}
	if s.repo == nil {
		return nil
	}

	store, err := s.repo.Load()
	if err != nil {
		return err
	}

	if originalName == "" {
		for _, existing := range store.Presets {
			if existing.Name == p.Name {
				return fmt.Errorf("preset %q already exists", p.Name)
			}
		}
		store.Presets = append(store.Presets, p)
	} else {
		idx := -1
		for i, existing := range store.Presets {
			if existing.Name == originalName {
				idx = i
				continue
			}
			if existing.Name == p.Name {
				return fmt.Errorf("preset %q already exists", p.Name)
			}
		}
		if idx == -1 {
			return fmt.Errorf("preset %q not found", originalName)
		}
		store.Presets[idx] = p
		if store.LastUsed == originalName {
			store.LastUsed = p.Name
		}
	}

	if err := s.repo.Save(store); err != nil {
		return err
	}
	s.emitChanged(store)
	return nil
}

// DeletePreset removes the preset named name and persists the result. If the
// store's LastUsed pointed at name, it's reassigned to the first remaining
// preset (or cleared if none remain).
//
// A no-op (returns nil without touching persistence) if persistence is
// disabled.
func (s *SettingsService) DeletePreset(name string) error {
	if s.repo == nil {
		return nil
	}

	store, err := s.repo.Load()
	if err != nil {
		return err
	}

	idx := -1
	for i, existing := range store.Presets {
		if existing.Name == name {
			idx = i
			break
		}
	}
	if idx == -1 {
		return fmt.Errorf("preset %q not found", name)
	}
	store.Presets = append(store.Presets[:idx], store.Presets[idx+1:]...)

	if store.LastUsed == name {
		if len(store.Presets) > 0 {
			store.LastUsed = store.Presets[0].Name
		} else {
			store.LastUsed = ""
		}
	}

	if err := s.repo.Save(store); err != nil {
		return err
	}
	s.emitChanged(store)
	return nil
}

// SetLastUsed updates which preset name was last selected, without emitting
// EventSettingsChanged (this is a lightweight, frequent update, not a
// preset edit that other windows need to react to).
//
// A no-op (returns nil without touching persistence) if persistence is
// disabled.
func (s *SettingsService) SetLastUsed(name string) error {
	if s.repo == nil {
		return nil
	}

	store, err := s.repo.Load()
	if err != nil {
		return err
	}
	store.LastUsed = name
	return s.repo.Save(store)
}

func (s *SettingsService) emitChanged(store settings.Store) {
	application.Get().Event.Emit(EventSettingsChanged, store)
}

// OpenWindow shows the settings window, creating it on first use. If it's
// already open, it's brought to the front instead of creating a duplicate.
func (s *SettingsService) OpenWindow() {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.win != nil {
		s.win.Focus()
		return
	}

	opts := application.WebviewWindowOptions{
		Title:  "Kue settings",
		Width:  640,
		Height: 560,
		// Follows the main window's AlwaysOnTop setting; otherwise, if the
		// main window is on top, the settings window could end up hidden
		// behind it.
		AlwaysOnTop:                s.currentConfig().AlwaysOnTop,
		Frameless:                  true,
		DefaultContextMenuDisabled: true,
		DevToolsEnabled:            true,
		BackgroundColour:           application.NewRGB(6, 7, 15),
		URL:                        "/?window=settings",
	}

	// Without an explicit Screen, the default WindowCentered placement
	// centers on the OS-default (primary) screen, which on a multi-monitor
	// setup can be a different monitor from the one the main window is on.
	// Center on the main window's screen instead (nil Screen — main window
	// unset or no screen found — falls back to the OS default).
	if s.mainWin != nil {
		x, y := s.mainWin.Position()
		w, h := s.mainWin.Size()
		opts.Screen = application.Get().Screen.ScreenNearestDipRect(application.Rect{X: x, Y: y, Width: w, Height: h})
	}

	win := application.Get().Window.NewWithOptions(opts)
	s.win = win

	win.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.win = nil
	})
	// IME (TSF) context workaround; see EventWindowFocus.
	win.OnWindowEvent(events.Windows.WindowSetFocus, func(_ *application.WindowEvent) {
		application.Get().Event.Emit(EventWindowFocus)
	})
}
