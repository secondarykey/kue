package services

import (
	"log/slog"
	"strings"

	"kue"
)

// SearchOptions holds the parameters a frontend search form submits.
type SearchOptions struct {
	Directory string
	Words     string
	Recursive bool
}

// SearchService wraps the kue search library for use as a Wails binding.
// It is the only place in this module allowed to import the kue library
// together with Wails-specific code.
type SearchService struct{}

func NewSearchService() *SearchService {
	return &SearchService{}
}

// Search runs a kue search over Directory for the space-separated Words and
// blocks until the search finishes, returning every matching file found.
//
// Per-file errors (e.g. permission denied, or unreadable filenames under
// Windows system folders like $RECYCLE.BIN) are expected when recursing over
// large trees; they're logged via slog rather than failing the whole call,
// so a caller always gets back whatever was successfully found.
func (s *SearchService) Search(opts SearchOptions) ([]*kue.Result, error) {

	words := strings.Fields(opts.Words)

	rec, err := kue.Search(
		kue.Directories(opts.Directory),
		kue.Words(words...),
		kue.Recursion(opts.Recursive),
	)
	if err != nil {
		return nil, err
	}
	defer rec.Close()

	var results []*kue.Result

	ended := false
	for {
		select {
		case r, ok := <-rec.ResultCh:
			if !ok {
				ended = true
				break
			}
			results = append(results, r)
		case e, ok := <-rec.ErrCh:
			if !ok {
				ended = true
				break
			}
			slog.Warn("kue search: skipped a file", "error", e)
		}
		if ended {
			break
		}
	}

	return results, nil
}
