package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// Repository loads and saves LastSearch as JSON under the OS's per-user
// config directory (e.g. %AppData%\<appName>\lastsearch.json on Windows).
type Repository struct {
	path string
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
	return &Repository{path: filepath.Join(configDir, "lastsearch.json")}, nil
}

// Load returns the zero LastSearch (not an error) if no settings have been
// saved yet.
func (r *Repository) Load() (LastSearch, error) {
	data, err := os.ReadFile(r.path)
	if os.IsNotExist(err) {
		return LastSearch{}, nil
	}
	if err != nil {
		return LastSearch{}, err
	}
	var s LastSearch
	if err := json.Unmarshal(data, &s); err != nil {
		return LastSearch{}, err
	}
	return s, nil
}

func (r *Repository) Save(s LastSearch) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(r.path, data, 0644)
}
