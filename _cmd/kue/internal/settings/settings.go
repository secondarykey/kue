// Package settings persists the desktop app's last-used search settings
// across restarts. It has no Wails dependency, per the "Wails stays in
// _cmd/" convention.
package settings

// LastSearch is the subset of a search form the app remembers between runs.
type LastSearch struct {
	Directory string `json:"directory"`
	Exclude   string `json:"exclude"`
}
