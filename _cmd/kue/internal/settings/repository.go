package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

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

// Load returns the saved Store. If presets.json doesn't exist yet, it falls
// back to migrating the legacy lastsearch.json (a single Directory/Exclude
// pair from before named presets existed) into a one-entry Store named
// "default". If neither file exists, it returns the zero Store (not an
// error) rather than failing on first run.
//
// Load does not write presets.json itself when migrating; the migrated Store
// is only persisted once the caller calls Save.
func (r *Repository) Load() (Store, error) {
	data, err := os.ReadFile(r.path)
	if err == nil {
		var s Store
		if err := json.Unmarshal(data, &s); err != nil {
			return Store{}, err
		}
		return s, nil
	}
	if !os.IsNotExist(err) {
		return Store{}, err
	}

	// presets.json doesn't exist yet: try migrating the legacy file.
	legacy, err := os.ReadFile(r.legacyPath)
	if os.IsNotExist(err) {
		return Store{}, nil
	}
	if err != nil {
		return Store{}, err
	}
	var last LastSearch
	if err := json.Unmarshal(legacy, &last); err != nil {
		return Store{}, err
	}
	if strings.TrimSpace(last.Directory) == "" {
		return Store{}, nil
	}
	return Store{
		Presets: []Preset{{
			Name:      "default",
			Directory: last.Directory,
			Exclude:   last.Exclude,
			Recursive: true,
		}},
		LastUsed: "default",
	}, nil
}

func (r *Repository) Save(s Store) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, data, 0644)
}
