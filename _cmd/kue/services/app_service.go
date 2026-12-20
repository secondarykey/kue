package services

// AppService exposes information about the running app itself (as opposed
// to search or settings) to the frontend.
type AppService struct {
	version string
}

// NewAppService takes the version main.go shows (displayVersion: the
// _cmd/kue/version file, or the next version with +DEV / +Local in
// non-release builds; see _cmd/build.go).
func NewAppService(version string) *AppService {
	return &AppService{version: version}
}

// Version returns the running app's version, e.g. "0.1.2" or "0.1.3+Local".
func (s *AppService) Version() string {
	return s.version
}
