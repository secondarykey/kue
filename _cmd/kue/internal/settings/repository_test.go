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
			{Name: "source", Directory: `D:\Go\Projects\kue`, Exclude: "node_modules .git", Recursive: true},
			{Name: "images", Directory: `D:\Photos`, Exclude: "*.tmp", IgnoreCase: true, FileNameOnly: true},
		},
		LastUsed: "images",
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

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
			{Name: "default", Directory: legacy.Directory, Exclude: legacy.Exclude, Recursive: true},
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
		Presets:  []Preset{{Name: "source", Directory: `D:\Other`, Recursive: true}},
		LastUsed: "source",
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected presets.json to take precedence over lastsearch.json: want %+v got %+v", want, got)
	}
}
