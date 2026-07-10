// Package settings persists the desktop app's named search presets across
// restarts. It has no Wails dependency, per the "Wails stays in _cmd/"
// convention.
package settings

// Preset is one named, saved search configuration. Fields mirror kue's
// search Arguments (see services.SearchOptions, which maps a Preset plus a
// Words string onto kue.Argument values).
type Preset struct {
	Name        string   `json:"name"`
	Directories []string `json:"directories"`
	// Include holds glob patterns (see kue.Include); a file must match at
	// least one to be searched. Empty means no filtering.
	Include []string `json:"include"`
	// Exclude holds glob patterns (see kue.Exclude); a matching file or
	// directory is pruned from the search entirely.
	Exclude      []string `json:"exclude"`
	Recursive    bool     `json:"recursive"`
	IgnoreCase   bool     `json:"ignoreCase"`
	FileNameOnly bool     `json:"fileNameOnly"`

	And       bool `json:"and"`       // AND-combine multiple Words (see kue.And)
	ScopeFile bool `json:"scopeFile"` // And's evaluation unit: false=same line, true=same file (see kue.Scope)
	// FirstMatchOnly, when true, maps to kue.ToLast(false) (stop scanning a
	// file after its first match). The zero value (false) corresponds to
	// kue's default kue.ToLast(true) (scan every matching line).
	FirstMatchOnly bool `json:"firstMatchOnly"`
	Binary         bool `json:"binary"` // also search binary files (see kue.Binary)

	LineSize     int    `json:"lineSize"`     // 0 = kue's default (256)
	TooLargeText string `json:"tooLargeText"` // "" = kue's default
	MemorySize   int    `json:"memorySize"`   // 0 = kue's default (64KB)
	ThreadSize   int    `json:"threadSize"`   // 0 = kue's default (GOMAXPROCS/2)
}

// Config holds app-wide settings that don't belong to any single preset
// (e.g. window behavior). If more search options need to be remembered
// per-preset in the future, add fields to Preset instead.
type Config struct {
	AlwaysOnTop bool `json:"alwaysOnTop"`
	// OpenCommand is the program used to open a search result's file when
	// clicked (see internal/opener and services.OpenService). "" means the
	// OS default (explorer / open / xdg-open).
	OpenCommand string `json:"openCommand"`
	// Transparent enables the main window's transparent-glass look. It is
	// applied purely by the frontend (a data attribute driving CSS; see
	// App.tsx/MainWindow.tsx): the window itself is always created with
	// BackgroundTypeTransparent — which can't be changed at runtime — and
	// an opaque CSS background makes it look solid, so toggling this takes
	// effect immediately with no restart.
	Transparent bool `json:"transparent"`
	// WindowSize selects the main window's size mode: "big", "middle" or
	// "small". "" means "big" (the original size), so files saved before
	// this field existed need no migration. It scales the search-row
	// controls (CSS variables keyed on a data attribute, like Transparent)
	// and the window dimensions (main.go's initial size and MainWindow.tsx's
	// WINDOW_SIZES); the results text is the same size in every mode.
	WindowSize string `json:"windowSize"`
}

// DefaultConfig returns the Config used when nothing has been saved yet
// (first run) or persistence is disabled.
func DefaultConfig() Config {
	return Config{AlwaysOnTop: true, Transparent: true, WindowSize: "big"}
}

// Store is the full contents of presets.json. If more search options need to
// be remembered per-preset in the future, add fields to Preset rather than
// here; app-wide (non-preset) settings belong on Config instead.
type Store struct {
	Presets  []Preset `json:"presets"`
	LastUsed string   `json:"lastUsed"` // name of the last-selected preset
	// Config holds app-wide settings that aren't tied to any one preset.
	Config Config `json:"config"`
	// Version is the on-disk schema version, written by Repository.Save and
	// used by Repository.Load to detect and migrate older formats. See
	// Repository for the migration from unversioned (v1) presets.json files.
	Version int `json:"version"`
}

// LastSearch is the subset of a search form the app used to remember between
// runs, before named presets. It's kept only so Repository.Load can migrate
// an existing lastsearch.json into a single "default" Preset.
type LastSearch struct {
	Directory string `json:"directory"`
	Exclude   string `json:"exclude"`
}
