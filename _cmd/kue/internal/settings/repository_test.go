package settings

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// newTestRepository redirects os.UserConfigDir() to a fresh temp directory
// so tests don't touch the real per-user config directory, and returns a
// Repository rooted there.
func newTestRepository(t *testing.T, appName string) *Repository {
	t.Helper()
	dir := t.TempDir()
	// os.UserConfigDir() reads a different env var per OS; set all three so
	// this test redirects it regardless of which platform runs it.
	t.Setenv("APPDATA", dir)         // windows
	t.Setenv("XDG_CONFIG_HOME", dir) // linux
	t.Setenv("HOME", dir)            // darwin (and linux fallback)

	repo, err := NewRepository(appName)
	if err != nil {
		t.Fatalf("NewRepository() error: %v", err)
	}
	return repo
}

func TestRepositoryRoundTrip(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-check-test")

	before, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() (before save) error: %v", err)
	}
	if !reflect.DeepEqual(before, Store{}) {
		t.Fatalf("expected zero Store before any save, got %+v", before)
	}

	want := Store{
		Presets: []Preset{
			{
				Name:        "source",
				Directories: []string{`D:\Go\Projects\kue`},
				Include:     []string{"*.go"},
				Exclude:     []string{"node_modules", ".git"},
				Recursive:   true,
			},
			{
				Name:           "images",
				Directories:    []string{`D:\Photos`, `D:\More Photos`},
				Exclude:        []string{"*.tmp"},
				IgnoreCase:     true,
				FileNameOnly:   true,
				And:            true,
				ScopeFile:      true,
				FirstMatchOnly: true,
				Binary:         true,
				LineSize:       512,
				TooLargeText:   "...(cut)",
				MemorySize:     1024 * 128,
				ThreadSize:     4,
			},
		},
		LastUsed: "images",
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	// Save must always write the current schema version, regardless of what
	// (if anything) the caller set on the Store it passed in.
	raw, err := os.ReadFile(repo.path)
	if err != nil {
		t.Fatalf("read presets.json: %v", err)
	}
	var onDisk struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal presets.json: %v", err)
	}
	if onDisk.Version != storeVersion {
		t.Fatalf("expected on-disk version %d, got %d", storeVersion, onDisk.Version)
	}

	want.Version = storeVersion
	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() (after save) error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch: want %+v got %+v", want, got)
	}
}

func TestLoadReturnsZeroStoreWhenNothingSaved(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-empty-test")

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !reflect.DeepEqual(got, Store{}) {
		t.Fatalf("expected zero Store, got %+v", got)
	}
}

func TestLoadMigratesLegacyLastSearch(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-migrate-test")

	legacy := LastSearch{Directory: `D:\Go\Projects\kue`, Exclude: "node_modules .git"}
	data, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy LastSearch: %v", err)
	}
	if err := os.WriteFile(repo.legacyPath, data, 0644); err != nil {
		t.Fatalf("write legacy lastsearch.json: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	want := Store{
		Presets: []Preset{
			{
				Name:        "default",
				Directories: []string{legacy.Directory},
				Exclude:     []string{"node_modules", ".git"},
				Recursive:   true,
			},
		},
		LastUsed: "default",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("migration mismatch: want %+v got %+v", want, got)
	}
}

func TestLoadIgnoresLegacyLastSearchWhenPresetsExist(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-precedence-test")

	legacy := LastSearch{Directory: `D:\Go\Projects\kue`, Exclude: "node_modules .git"}
	legacyData, err := json.MarshalIndent(legacy, "", "  ")
	if err != nil {
		t.Fatalf("marshal legacy LastSearch: %v", err)
	}
	if err := os.WriteFile(repo.legacyPath, legacyData, 0644); err != nil {
		t.Fatalf("write legacy lastsearch.json: %v", err)
	}

	want := Store{
		Presets:  []Preset{{Name: "source", Directories: []string{`D:\Other`}, Recursive: true}},
		LastUsed: "source",
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	want.Version = storeVersion

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected presets.json to take precedence over lastsearch.json: want %+v got %+v", want, got)
	}
}

// TestLoadMigratesV1Presets covers upgrading an existing presets.json
// written before Store had a Version field and Preset had a single
// Directory string / space-separated Exclude string (the schema this
// package originally shipped with).
func TestLoadMigratesV1Presets(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-v1-migrate-test")

	v1 := storeV1{
		Presets: []presetV1{
			{
				Name:         "source",
				Directory:    `D:\Go\Projects\kue`,
				Exclude:      "node_modules .git",
				Recursive:    true,
				IgnoreCase:   false,
				FileNameOnly: false,
			},
			{
				Name:       "images",
				Directory:  `D:\Photos`,
				IgnoreCase: true,
			},
		},
		LastUsed: "images",
	}
	data, err := json.MarshalIndent(v1, "", "  ")
	if err != nil {
		t.Fatalf("marshal v1 store: %v", err)
	}
	if err := os.WriteFile(repo.path, data, 0644); err != nil {
		t.Fatalf("write v1 presets.json: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	want := Store{
		Presets: []Preset{
			{
				Name:        "source",
				Directories: []string{`D:\Go\Projects\kue`},
				Exclude:     []string{"node_modules", ".git"},
				Recursive:   true,
			},
			{
				Name:        "images",
				Directories: []string{`D:\Photos`},
				IgnoreCase:  true,
			},
		},
		LastUsed: "images",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("v1 migration mismatch: want %+v got %+v", want, got)
	}

	// Migration must not write the converted Store back on its own; only a
	// subsequent Save should persist it (in the current version).
	raw, err := os.ReadFile(repo.path)
	if err != nil {
		t.Fatalf("read presets.json: %v", err)
	}
	var onDisk struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal presets.json: %v", err)
	}
	if onDisk.Version != 0 {
		t.Fatalf("expected Load not to rewrite presets.json, but on-disk version is now %d", onDisk.Version)
	}
}
