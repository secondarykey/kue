# kue desktop

A Wails v3 desktop UI for the [`kue`](../../) search library: pick a directory, enter
words to find, and see matching files and lines stream in as they're found.

## Development

```powershell
wails3 dev
```

## Build

```powershell
wails3 task build
```

## Regenerating bindings

After changing anything in `services/`, regenerate the frontend bindings:

```powershell
wails3 generate bindings -clean=true -ts -i
```

## Structure

- `main.go` — Wails app/window setup; registers `services.SearchService` and
  the `search:*` event types (`init()`, for typed bindings); builds the
  `internal/settings.Repository` used to remember the last search.
- `services/search_service.go` — the only file that imports both the `kue`
  library and Wails; wraps `kue.Search` for use as a Wails Service.
- `internal/settings/` — persists the last-used Directory/Exclude to a JSON
  file under the OS's per-user config dir; no Wails dependency.
- `frontend/` — React + TypeScript UI (`src/App.tsx`).
- `frontend/bindings/` — generated JS/TS bindings (committed, regenerate as above).

## Streaming search results

`SearchService.Search` returns almost immediately (once `kue.Search` has
validated its arguments and started) rather than blocking until the whole
search finishes: a search over a large tree can find results too large to
marshal back over one RPC response in reasonable time. Instead it streams:

- `search:result` — one event per matching `kue.Result`, as found.
- `search:progress` — periodic scan progress (`ProgressEvent`), roughly
  every 800ms (`kue`'s own progress-tick interval).
- `search:done` — sent once, when the search (or its cancellation) finishes.

`SearchService.Cancel()` stops whatever search is currently running (a new
`Search()` call also cancels any search already in progress). This matters
because scanning a large tree without `kue.Exclude`/`kue.Pattern` narrowing
it down (e.g. an entire drive, or a directory containing `node_modules` or a
Go module cache) can take a very long time or turn up an unmanageably large
number of results.

## Remembering the last search

The UI exposes `kue.Exclude` as a space-separated globs field (e.g.
`node_modules .git *.zip`). Directory and Exclude are saved (via
`internal/settings.Repository`, JSON under `os.UserConfigDir()/kue/`) every
time a search successfully starts, and the frontend loads them back on
mount via `SearchService.LastSearch()` to prefill the form. Words/Recursive
are intentionally not remembered — they change per-search far more often
than the directory/exclude set does.
