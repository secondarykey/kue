// Package settings persists the desktop app's named search presets across
// restarts. It has no Wails dependency, per the "Wails stays in _cmd/"
// convention.
package settings

// Preset is one named, saved search configuration.
type Preset struct {
	Name      string `json:"name"`
	Directory string `json:"directory"`
	// Exclude holds space-separated glob patterns (see kue.Exclude), the same
	// format as SearchOptions.Exclude.
	Exclude      string `json:"exclude"`
	Recursive    bool   `json:"recursive"`
	IgnoreCase   bool   `json:"ignoreCase"`
	FileNameOnly bool   `json:"fileNameOnly"`
}

// Store is the full contents of presets.json. If more search options need to
// be remembered per-preset in the future, add fields to Preset rather than
// here.
type Store struct {
	Presets  []Preset `json:"presets"`
	LastUsed string   `json:"lastUsed"` // name of the last-selected preset
}

// LastSearch is the subset of a search form the app used to remember between
// runs, before named presets. It's kept only so Repository.Load can migrate
// an existing lastsearch.json into a single "default" Preset.
type LastSearch struct {
	Directory string `json:"directory"`
	Exclude   string `json:"exclude"`
}
