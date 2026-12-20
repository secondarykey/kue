package services

import (
	"context"
	"log/slog"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/secondarykey/kue"
)

// Event names emitted by SearchService.Search while a search is running.
const (
	EventSearchResult   = "search:result"
	EventSearchProgress = "search:progress"
	EventSearchDone     = "search:done"
)

// SearchOptions holds the parameters a frontend search form submits. Fields
// mirror settings.Preset (plus Words, which isn't persisted); see Search for
// how each maps onto a kue.Argument.
type SearchOptions struct {
	Directories []string
	Words       string
	Recursive   bool
	// Include holds glob patterns (see kue.Include); a file must match at
	// least one to be searched. Empty means no filtering.
	Include []string
	// Exclude holds glob patterns (see kue.Exclude); a matching file or
	// directory is pruned from the search entirely.
	Exclude []string
	// IgnoreCase enables ASCII case-insensitive matching (see kue.Lowwer).
	IgnoreCase bool
	// FileNameOnly matches Words against file names instead of file
	// contents, without opening/reading files (see kue.Target).
	FileNameOnly bool

	// And AND-combines multiple Words instead of the default OR (see
	// kue.And).
	And bool
	// ScopeFile selects And's evaluation unit for content search: false
	// requires all Words on the same line, true requires all Words
	// somewhere in the file (see kue.Scope).
	ScopeFile bool
	// FirstMatchOnly stops scanning a file after its first match, instead
	// of collecting every matching line (see kue.ToLast, inverted).
	FirstMatchOnly bool
	// Binary also searches binary files, instead of skipping them (see
	// kue.Binary).
	Binary bool

	// LineSize caps how many bytes of a matching line are kept before
	// truncation. 0 uses kue's default. Must be > 0 if set (see kue.LineSize).
	LineSize int
	// TooLargeText is the suffix appended to a line truncated at LineSize.
	// "" uses kue's default (see kue.TooLargeText).
	TooLargeText string
	// MemorySize sets the byte size of the read buffer used to scan each
	// file. 0 uses kue's default. Must be > 0 if set (see kue.MemorySize).
	MemorySize int
	// ThreadSize sets the maximum number of files scanned concurrently. 0
	// uses kue's default. Must be > 0 if set (see kue.ThreadSize).
	ThreadSize int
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
}

func NewSearchService() *SearchService {
	return &SearchService{}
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

	target := kue.TargetContent
	if opts.FileNameOnly {
		target = kue.TargetFileName
	}

	scope := kue.ScopeLine
	if opts.ScopeFile {
		scope = kue.ScopeFile
	}

	ctx, cancel := context.WithCancel(context.Background())

	s.mu.Lock()
	if s.cancel != nil {
		s.cancel()
	}
	s.cancel = cancel
	s.mu.Unlock()

	params := []kue.Argument{
		kue.Directories(opts.Directories...),
		kue.Words(words...),
		kue.Recursion(opts.Recursive),
		kue.Include(opts.Include...),
		kue.Exclude(opts.Exclude...),
		kue.Lowwer(opts.IgnoreCase),
		kue.Target(target),
		kue.And(opts.And),
		kue.Scope(scope),
		kue.ToLast(!opts.FirstMatchOnly),
		kue.Binary(opts.Binary),
		kue.Context(ctx),
	}
	if opts.LineSize > 0 {
		params = append(params, kue.LineSize(opts.LineSize))
	}
	if opts.TooLargeText != "" {
		params = append(params, kue.TooLargeText(opts.TooLargeText))
	}
	if opts.MemorySize > 0 {
		params = append(params, kue.MemorySize(opts.MemorySize))
	}
	if opts.ThreadSize > 0 {
		params = append(params, kue.ThreadSize(opts.ThreadSize))
	}

	rec, err := kue.Search(params...)
	if err != nil {
		cancel()
		return err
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

	// Drain until both ResultCh and ErrCh have closed (a drained channel is
	// set to nil, which disables its case): kue closes them together after
	// all sends, but ResultCh is buffered, so stopping as soon as either one
	// reads closed could drop results still sitting in the other.
	resultCh, errCh, progressCh := rec.ResultCh, rec.ErrCh, rec.ProgressCh
	for resultCh != nil || errCh != nil {
		select {
		case r, ok := <-resultCh:
			if !ok {
				resultCh = nil
				continue
			}
			app.Event.Emit(EventSearchResult, r)
		case e, ok := <-errCh:
			if !ok {
				errCh = nil
				continue
			}
			slog.Warn("kue search: skipped a file", "error", e)
		case p, ok := <-progressCh:
			if !ok {
				progressCh = nil
				continue
			}
			app.Event.Emit(EventSearchProgress, progressEvent(p))
		}
	}

	// kue only sends progress on its 800ms tick, never a final snapshot, so
	// a search finishing before the first tick would otherwise leave the
	// frontend with no progress event at all (a 0 file-count denominator) —
	// and a longer one with counts up to 800ms stale. Receiver.Progress's
	// atomic counters are final once the channels have closed.
	app.Event.Emit(EventSearchProgress, progressEvent(rec.Progress))
	app.Event.Emit(EventSearchDone, DoneEvent{Cancelled: ctx.Err() != nil})
}

func progressEvent(p *kue.Progress) ProgressEvent {
	return ProgressEvent{
		FilesScanned: int(p.Path.Load()),
		FilesMatched: int(p.FindPath.Load()),
		FilesDone:    int(p.Done.Load()),
		Complete:     p.SearchDone(),
	}
}
