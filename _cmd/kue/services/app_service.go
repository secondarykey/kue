package services

// AppService exposes information about the running app itself (as opposed
// to search or settings) to the frontend.
type AppService struct {
	version string
}

// NewAppService takes the app version embedded from _cmd/kue/version by
// main.go (the single source of truth; see _cmd/version.go).
func NewAppService(version string) *AppService {
	return &AppService{version: version}
}

// Version returns the running app's version, e.g. "0.1.1".
func (s *AppService) Version() string {
	return s.version
}
