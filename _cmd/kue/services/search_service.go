package services

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"kue"
	"kue-desktop/internal/settings"
)

// Event names emitted by SearchService.Search while a search is running.
const (
	EventSearchResult   = "search:result"
	EventSearchProgress = "search:progress"
	EventSearchDone     = "search:done"
)

// SearchOptions holds the parameters a frontend search form submits.
type SearchOptions struct {
	Directory string
	Words     string
	Recursive bool
	// Exclude holds space-separated glob patterns (see kue.Exclude), e.g.
	// "node_modules .git *.zip".
	Exclude string
	// IgnoreCase enables ASCII case-insensitive matching (see kue.Lowwer).
	IgnoreCase bool
	// FileNameOnly matches Words against file names instead of file
	// contents, without opening/reading files (see kue.Target).
	FileNameOnly bool
}

// ProgressEvent is the EventSearchProgress payload: a JSON-friendly snapshot
// of kue.Progress's atomic counters, sent roughly every 800ms while a search
// is running (kue's own progress-tick interval).
type ProgressEvent struct {
	FilesScanned int  `json:"filesScanned"`
	FilesMatched int  `json:"filesMatched"`
	FilesDone    int  `json:"filesDone"`
	Complete     bool `json:"complete"`
}

// DoneEvent is the EventSearchDone payload, sent once a search (or its
// cancellation) has fully finished.
type DoneEvent struct {
	Cancelled bool `json:"cancelled"`
}

// SearchService wraps the kue search library for use as a Wails binding.
// It is the only place in this module allowed to import the kue library
// together with Wails-specific code.
//
// Search streams results back as they're found via events (EventSearchResult,
// EventSearchProgress, EventSearchDone) rather than blocking until the whole
// search finishes and returning one large result: a search over a big enough
// tree can turn up a result set too large to marshal/transfer back to the
// frontend in a single RPC response in reasonable time.
type SearchService struct {
	mu     sync.Mutex
	cancel context.CancelFunc

	// repo persists Directory/Exclude between runs. May be nil (persistence
	// disabled) if the repository couldn't be created; see NewSearchService.
	repo *settings.Repository
}

func NewSearchService(repo *settings.Repository) *SearchService {
	return &SearchService{repo: repo}
}

// LastSearch returns the Directory/Exclude values saved by the most recent
// successful Search call, or a zero LastSearch if none has been saved yet
// (or persistence is disabled).
func (s *SearchService) LastSearch() (settings.LastSearch, error) {
	if s.repo == nil {
		return settings.LastSearch{}, nil
	}
	return s.repo.Load()
}

// Search starts a kue search over Directory for the space-separated Words
// and returns immediately (validation errors from kue.Search excepted).
// Matching files stream to the frontend one at a time via EventSearchResult
// as they're found, periodic ProgressEvents via EventSearchProgress, and a
// DoneEvent via EventSearchDone once finished.
//
// Starting a new Search cancels any search already in progress.
//
// Per-file errors (e.g. permission denied, or unreadable filenames under
// Windows system folders like $RECYCLE.BIN) are expected when recursing over
// large trees; they're logged via slog rather than surfaced to the frontend.
func (s *SearchService) Search(opts SearchOptions) error {

	words := strings.Fields(opts.Words)
	exclude := strings.Fields(opts.Exclude)

	target := kue.TargetContent
	if opts.FileNameOnly {
		target = kue.TargetFileName
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = cancel
	s.mu.Unlock()

	rec, err := kue.Search(
		kue.Directories(opts.Directory),
		kue.Words(words...),
		kue.Recursion(opts.Recursive),
		kue.Exclude(exclude...),
		kue.Lowwer(opts.IgnoreCase),
		kue.Target(target),
		kue.Context(ctx),
	)
	if err != nil {
		cancel()
		return err
	}

	if s.repo != nil {
		last := settings.LastSearch{Directory: opts.Directory, Exclude: opts.Exclude}
		if err := s.repo.Save(last); err != nil {
			slog.Warn("failed to save last search settings", "error", err)
		}
	}

	go s.stream(ctx, rec)

	return nil
}

// Cancel stops the search started by the most recent Search call, if any is
// still running. It's a no-op if no search is running.
func (s *SearchService) Cancel() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (s *SearchService) stream(ctx context.Context, rec *kue.Receiver) {
	defer rec.Close()

	app := application.Get()

	ended := false
	for {
		select {
		case r, ok := <-rec.ResultCh:
			if !ok {
				ended = true
				break
			}
			app.Event.Emit(EventSearchResult, r)
		case e, ok := <-rec.ErrCh:
			if !ok {
				ended = true
				break
			}
			slog.Warn("kue search: skipped a file", "error", e)
		case p, ok := <-rec.ProgressCh:
			if !ok {
				break
			}
			app.Event.Emit(EventSearchProgress, ProgressEvent{
				FilesScanned: int(p.Path.Load()),
				FilesMatched: int(p.FindPath.Load()),
				FilesDone:    int(p.Done.Load()),
				Complete:     p.SearchDone(),
			})
		}
		if ended {
			break
		}
	}

	app.Event.Emit(EventSearchDone, DoneEvent{Cancelled: ctx.Err() != nil})
}
