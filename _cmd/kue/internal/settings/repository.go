package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// storeVersion is the current on-disk schema version written by Save and
// expected (or migrated from) by Load. Bump this and add a migration branch
// in Load whenever Preset's fields change in a way that breaks decoding an
// older presets.json.
//
// v3 added Store.Config (app-wide settings not tied to a preset, starting
// with AlwaysOnTop). Files at v2 and below never had a Config field, so
// decodeStore fills it in with DefaultConfig() for those.
//
// v4 added Config.Transparent. v3 shipped while the main window's
// transparent look was unconditional, so decodeStore sets Transparent=true
// on v3 files (preserving their appearance) while keeping the rest of
// their Config.
const storeVersion = 4

// Repository loads and saves a Store as JSON under the OS's per-user config
// directory (e.g. %AppData%\<appName>\presets.json on Windows).
type Repository struct {
	path       string // presets.json
	legacyPath string // lastsearch.json, read only for migration
}

func NewRepository(appName string) (*Repository, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	configDir := filepath.Join(dir, appName)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return nil, err
	}
	return &Repository{
		path:       filepath.Join(configDir, "presets.json"),
		legacyPath: filepath.Join(configDir, "lastsearch.json"),
	}, nil
}

// presetV1 and storeV1 are the pre-Version presets.json schema (Preset had a
// single Directory string and a space-separated Exclude string, rather than
// []string fields). Kept only so Load can migrate an old file into the
// current Store; never written.
type presetV1 struct {
	Name         string `json:"name"`
	Directory    string `json:"directory"`
	Exclude      string `json:"exclude"`
	Recursive    bool   `json:"recursive"`
	IgnoreCase   bool   `json:"ignoreCase"`
	FileNameOnly bool   `json:"fileNameOnly"`
}

type storeV1 struct {
	Presets  []presetV1 `json:"presets"`
	LastUsed string     `json:"lastUsed"`
}

// Load returns the saved Store. If presets.json doesn't exist yet, it falls
// back to migrating the legacy lastsearch.json (a single Directory/Exclude
// pair from before named presets existed) into a one-entry Store named
// "default". If neither file exists, it returns the zero Store (not an
// error) rather than failing on first run.
//
// Load does not write presets.json itself when migrating (from either
// lastsearch.json or an unversioned v1 presets.json); the migrated Store is
// only persisted once the caller calls Save, which always writes the
// current version.
//
// Invariant: Load always returns a Store whose Config is fully populated
// (DefaultConfig() if nothing on disk said otherwise) — callers never need
// to special-case a zero-value Config themselves.
func (r *Repository) Load() (Store, error) {
	data, err := os.ReadFile(r.path)
	if err == nil {
		return decodeStore(data)
	}
	if !os.IsNotExist(err) {
		return Store{}, err
	}

	// presets.json doesn't exist yet: try migrating the legacy file.
	legacy, err := os.ReadFile(r.legacyPath)
	if os.IsNotExist(err) {
		return Store{Config: DefaultConfig()}, nil
	}
	if err != nil {
		return Store{}, err
	}
	var last LastSearch
	if err := json.Unmarshal(legacy, &last); err != nil {
		return Store{}, err
	}
	if strings.TrimSpace(last.Directory) == "" {
		return Store{Config: DefaultConfig()}, nil
	}
	return Store{
		Presets: []Preset{{
			Name:        "default",
			Directories: []string{last.Directory},
			Exclude:     splitFields(last.Exclude),
			Recursive:   true,
		}},
		LastUsed: "default",
		Config:   DefaultConfig(),
	}, nil
}

// splitFields is strings.Fields, but returns nil (rather than a non-nil
// empty slice) when s has no fields, so a Preset converted from a legacy
// format round-trips to the same zero value as one that never set the
// field in the first place.
func splitFields(s string) []string {
	f := strings.Fields(s)
	if len(f) == 0 {
		return nil
	}
	return f
}

// decodeStore decodes presets.json's contents, migrating from the
// unversioned v1 schema or the pre-Config v2 schema if needed.
func decodeStore(data []byte) (Store, error) {
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return Store{}, err
	}

	if probe.Version >= 4 {
		var s Store
		if err := json.Unmarshal(data, &s); err != nil {
			return Store{}, err
		}
		return s, nil
	}

	if probe.Version == 3 {
		// v3 predates Config.Transparent; the transparent look was
		// unconditional then, so preserve it while keeping the rest of the
		// stored Config.
		var s Store
		if err := json.Unmarshal(data, &s); err != nil {
			return Store{}, err
		}
		s.Config.Transparent = true
		return s, nil
	}

	if probe.Version == 2 {
		// v2 predates Config; it always behaved as if AlwaysOnTop were true.
		var s Store
		if err := json.Unmarshal(data, &s); err != nil {
			return Store{}, err
		}
		s.Config = DefaultConfig()
		return s, nil
	}

	// Version == 0: either a genuinely absent field (v1) or an unexpected
	// value; treat both as v1 since that's the only older schema that ever
	// shipped.
	var v1 storeV1
	if err := json.Unmarshal(data, &v1); err != nil {
		return Store{}, err
	}
	var presets []Preset
	for _, p := range v1.Presets {
		var dirs []string
		if strings.TrimSpace(p.Directory) != "" {
			dirs = []string{p.Directory}
		}
		presets = append(presets, Preset{
			Name:         p.Name,
			Directories:  dirs,
			Exclude:      splitFields(p.Exclude),
			Recursive:    p.Recursive,
			IgnoreCase:   p.IgnoreCase,
			FileNameOnly: p.FileNameOnly,
		})
	}
	return Store{Presets: presets, LastUsed: v1.LastUsed, Config: DefaultConfig()}, nil
}

func (r *Repository) Save(s Store) error {
	s.Version = storeVersion
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, data, 0644)
}
