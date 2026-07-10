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
	if !reflect.DeepEqual(before, Store{Config: DefaultConfig()}) {
		t.Fatalf("expected zero Store (with default Config) before any save, got %+v", before)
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
		Config:   Config{AlwaysOnTop: false},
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
	want := Store{Config: DefaultConfig()}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("expected zero Store with default Config, got %+v", got)
	}
	if !got.Config.AlwaysOnTop {
		t.Fatalf("expected DefaultConfig().AlwaysOnTop to be true on first run, got %+v", got.Config)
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
		Config:   DefaultConfig(),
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
		Config:   DefaultConfig(),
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

// TestLoadMigratesV2Store covers upgrading an existing presets.json written
// before Store had a Config field (storeVersion 2, the schema this package
// shipped with immediately before AlwaysOnTop became configurable). v2
// always behaved as if AlwaysOnTop were true, so Load should fill in
// DefaultConfig() while preserving the presets untouched.
func TestLoadMigratesV2Store(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-v2-migrate-test")

	// Shape of Store as it existed at storeVersion 2, before the Config
	// field was added.
	type storeV2 struct {
		Presets  []Preset `json:"presets"`
		LastUsed string   `json:"lastUsed"`
		Version  int      `json:"version"`
	}
	v2 := storeV2{
		Presets: []Preset{
			{Name: "source", Directories: []string{`D:\Go\Projects\kue`}, Recursive: true},
		},
		LastUsed: "source",
		Version:  2,
	}
	data, err := json.MarshalIndent(v2, "", "  ")
	if err != nil {
		t.Fatalf("marshal v2 store: %v", err)
	}
	if err := os.WriteFile(repo.path, data, 0644); err != nil {
		t.Fatalf("write v2 presets.json: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	want := Store{
		Presets: []Preset{
			{Name: "source", Directories: []string{`D:\Go\Projects\kue`}, Recursive: true},
		},
		LastUsed: "source",
		Config:   DefaultConfig(),
		Version:  2,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("v2 migration mismatch: want %+v got %+v", want, got)
	}
	if !got.Config.AlwaysOnTop {
		t.Fatalf("expected v2 store to migrate to AlwaysOnTop=true, got %+v", got.Config)
	}
}

// TestConfigRoundTripsAndWritesCurrentVersion covers saving a non-default
// Config and reading it back, and confirms Save always stamps the current
// (v3+) on-disk version.
func TestConfigRoundTripsAndWritesCurrentVersion(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-config-roundtrip-test")

	want := Store{
		Presets:  []Preset{{Name: "source", Directories: []string{`D:\Go\Projects\kue`}, Recursive: true}},
		LastUsed: "source",
		Config:   Config{AlwaysOnTop: false},
	}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}
	want.Version = storeVersion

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

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round-trip mismatch: want %+v got %+v", want, got)
	}
	if got.Config.AlwaysOnTop {
		t.Fatalf("expected AlwaysOnTop=false to round-trip, got %+v", got.Config)
	}
}

// TestLoadMigratesV3Store covers upgrading a presets.json written before
// Config had a Transparent field (storeVersion 3). The transparent look was
// unconditional back then, so Load should set Transparent=true while
// preserving the rest of the stored Config and presets.
func TestLoadMigratesV3Store(t *testing.T) {
	repo := newTestRepository(t, "kue-repo-v3-migrate-test")

	// Shape of Config/Store as they existed at storeVersion 3, before the
	// Transparent field was added. AlwaysOnTop=false and a custom
	// OpenCommand are deliberately non-default to prove they survive.
	type configV3 struct {
		AlwaysOnTop bool   `json:"alwaysOnTop"`
		OpenCommand string `json:"openCommand"`
	}
	type storeV3 struct {
		Presets  []Preset `json:"presets"`
		LastUsed string   `json:"lastUsed"`
		Config   configV3 `json:"config"`
		Version  int      `json:"version"`
	}
	v3 := storeV3{
		Presets: []Preset{
			{Name: "source", Directories: []string{`D:\Go\Projects\kue`}, Recursive: true},
		},
		LastUsed: "source",
		Config:   configV3{AlwaysOnTop: false, OpenCommand: "notepad"},
		Version:  3,
	}
	data, err := json.MarshalIndent(v3, "", "  ")
	if err != nil {
		t.Fatalf("marshal v3 store: %v", err)
	}
	if err := os.WriteFile(repo.path, data, 0644); err != nil {
		t.Fatalf("write v3 presets.json: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	want := Store{
		Presets: []Preset{
			{Name: "source", Directories: []string{`D:\Go\Projects\kue`}, Recursive: true},
		},
		LastUsed: "source",
		Config:   Config{AlwaysOnTop: false, OpenCommand: "notepad", Transparent: true},
		Version:  3,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("v3 migration mismatch: want %+v got %+v", want, got)
	}
}
