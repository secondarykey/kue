package settings

import "testing"

func TestRepositoryRoundTrip(t *testing.T) {
	dir := t.TempDir()
	// os.UserConfigDir() reads a different env var per OS; set all three so
	// this test redirects it regardless of which platform runs it.
	t.Setenv("APPDATA", dir)         // windows
	t.Setenv("XDG_CONFIG_HOME", dir) // linux
	t.Setenv("HOME", dir)            // darwin (and linux fallback)

	repo, err := NewRepository("kue-repo-check-test")
	if err != nil {
		t.Fatalf("NewRepository() error: %v", err)
	}

	before, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() (before save) error: %v", err)
	}
	if before != (LastSearch{}) {
		t.Fatalf("expected zero LastSearch before any save, got %+v", before)
	}

	want := LastSearch{Directory: `D:\Go\Projects\kue`, Exclude: "node_modules .git"}
	if err := repo.Save(want); err != nil {
		t.Fatalf("Save() error: %v", err)
	}

	got, err := repo.Load()
	if err != nil {
		t.Fatalf("Load() (after save) error: %v", err)
	}
	if got != want {
		t.Fatalf("round-trip mismatch: want %+v got %+v", want, got)
	}
}
