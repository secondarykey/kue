package services

import (
	"path/filepath"

	"kue-desktop/internal/opener"
	"kue-desktop/internal/settings"
)

// OpenService opens a search result's file with the program configured in
// settings.Config.OpenCommand, or the OS default (explorer / open /
// xdg-open) if that's blank. It's kept separate from SearchService since
// SearchService doesn't touch persistence.
type OpenService struct {
	// repo may be nil (persistence disabled); OpenResult then falls back to
	// settings.DefaultConfig(), same as SettingsService.currentConfig.
	repo *settings.Repository
}

func NewOpenService(repo *settings.Repository) *OpenService {
	return &OpenService{repo: repo}
}

// OpenResult opens the file at root/relativePath (a kue.Result's Root and
// RelativePath) with the configured OpenCommand, joining them into a full OS
// path first (RelativePath is always fs.FS-style, "/"-separated).
func (s *OpenService) OpenResult(root, relativePath string) error {
	full := filepath.Join(root, filepath.FromSlash(relativePath))

	cfg := settings.DefaultConfig()
	if s.repo != nil {
		if stored, err := s.repo.Load(); err == nil {
			cfg = stored.Config
		}
	}

	return opener.Open(full, cfg.OpenCommand)
}
