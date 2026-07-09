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

// SettingsService manages named search presets and the settings window used
// to edit them. It is the only place besides SearchService allowed to import
// both the kue-desktop settings package and Wails-specific code, per the
// "Wails dependency stays in _cmd/" convention.
type SettingsService struct {
	mu  sync.Mutex
	win *application.WebviewWindow // open settings window, nil if not open

	// repo persists presets between runs. May be nil (persistence disabled)
	// if the repository couldn't be created; see main.go.
	repo *settings.Repository
}

func NewSettingsService(repo *settings.Repository) *SettingsService {
	return &SettingsService{repo: repo}
}

// Store returns the persisted presets and last-used preset name, or a zero
// Store if persistence is disabled or nothing has been saved yet. Intended
// for the frontend to call once on startup.
func (s *SettingsService) Store() (settings.Store, error) {
	if s.repo == nil {
		return settings.Store{}, nil
	}
	return s.repo.Load()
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

	win := application.Get().Window.NewWithOptions(application.WebviewWindowOptions{
		Title:                      "kue settings",
		Width:                      640,
		Height:                     560,
		AlwaysOnTop:                true, // the main window is AlwaysOnTop; without this the settings window can end up hidden behind it
		Frameless:                  true,
		DefaultContextMenuDisabled: true,
		DevToolsEnabled:            true,
		BackgroundColour:           application.NewRGB(6, 7, 15),
		URL:                        "/?window=settings",
	})
	s.win = win

	win.OnWindowEvent(events.Common.WindowClosing, func(_ *application.WindowEvent) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.win = nil
	})
}
