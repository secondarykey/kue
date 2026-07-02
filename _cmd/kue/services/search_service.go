package services

import (
	"errors"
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
	var searchErr error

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
			searchErr = errors.Join(searchErr, e)
		}
		if ended {
			break
		}
	}

	return results, searchErr
}
