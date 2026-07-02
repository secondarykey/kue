# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

`kue` is a Go library for asynchronous, concurrent file-content search (grep-like). The root module (`module kue`, Go 1.21) is the library itself. Two consumers live under `_cmd/` and are excluded from the root module by the `_` prefix (Go ignores directories starting with `_`):

- `_cmd/httpsample` — an HTTP server (`main.go`, `handler.go`) exposing search over SSE-like chunked responses, with a static UI in `_assets`. Part of the root `kue` module (no separate go.mod).
- `_cmd/kue` — a **Wails v3** desktop app (its own `go.mod`, `module kue-desktop`, Go 1.25, plus a React+TypeScript `frontend/`) that wraps the root `kue` library as a search UI. Its `go.mod` requires the root library as `kue` via `replace kue => ../..` (the two modules can't share the literal name `kue`, hence `kue-desktop`). Wails-specific code is confined to `_cmd/kue/services/search_service.go` (`SearchService.Search`, bound as a Wails Service in `main.go`), per the "Wails dependency stays in `_cmd/`" convention — it's the only file that imports both `kue` and `github.com/wailsapp/wails/v3`. `SearchService.Search` runs a `kue.Search(...)` synchronously to completion (draining `ResultCh`/`ErrCh` with the `select`-until-both-closed pattern from `kue_test.go`'s `receiveResults`) and returns all `*kue.Result`s at once — there's no incremental/streaming UI (no progress events) yet. The frontend (`frontend/src/App.tsx`) is a directory picker (native OS dialog via `@wailsio/runtime`'s `Dialogs.OpenFile` with `CanChooseDirectories: true`) + space-separated words input + a `Recursive` checkbox, calling the generated binding `SearchService.Search({Directory, Words, Recursive})` and rendering the returned results (relative path + matched lines).

## Commands

Run all commands from the repo root unless noted.

```powershell
go build ./...          # build the library (root module only; _cmd/kue is a separate module)
go test ./...            # run all tests
go test -run TestSearch . -v         # run a single test
go vet ./...
```

For the Wails v3 desktop app (separate module, requires the `wails3` CLI — `v3.0.0-alpha2.110` at the time this was written):

```powershell
cd _cmd/kue
go build ./...
wails3 dev                              # dev mode with hot reload (Vite dev server)
wails3 generate bindings -clean=true -ts -i   # regenerate frontend/bindings/ after changing services/*.go (matches build/Taskfile.yml's flags)
```

`wails.json` is a leftover from `wails3 init` and is **not** used for building in v3 — build config lives in `_cmd/kue/build/config.yml`, and the actual build/dev/package tasks are defined in `_cmd/kue/Taskfile.yml` (requires the `task` CLI, not installed in this environment as of this writing — `wails3 dev`/`wails3 generate bindings` work standalone without it). `frontend/bindings/` is generated output, committed (not gitignored) so the app builds without regenerating; regenerate it after any signature/type change in `_cmd/kue/services/`, since the generated JS/TS calls Go methods by a hash ID derived from the package/method signature, and a stale binding fails silently (wrong ID) rather than erroring.

For the HTTP sample:

```powershell
go run ./_cmd/httpsample -port 8888 <dir1> <dir2>
```

## Conventions

- Library code (`kue.go`, `argument.go`, `searcher.go`) logs only via `log/slog`'s default logger — never the standard `log` package. `slog`'s default handler writes to stderr, so the library is silent on stdout unless a caller reconfigures `slog.SetDefault` (as `_cmd/httpsample/main.go` does, redirecting to `os.Stdout`). This keeps stdout free for consumers to use as they see fit.

## Architecture

The library's core flow, entirely in the root package (`kue.go`, `argument.go`, `searcher.go`):

1. **`Search(params ...Argument) (*Receiver, error)`** (`kue.go`) is the public entry point. It builds an `*Arguments` struct via the functional-options pattern (each `Argument` is `func(*Arguments) error`), validates it (`Directories` and `Words` are required), and kicks off search asynchronously in a goroutine. It returns immediately with a `*Receiver` the caller drains.

2. **Functional options** (`argument.go`): `Directories(...)`, `FS(name, fsys)`, `Words(...)`, `Recursion(bool)`, `Pattern(string)` (glob, `;`-separated for multiple patterns — a single string, not variadic, so a raw CLI flag value like `_cmd/httpsample/main.go`'s `-pattern` can be passed straight through), `Exclude(...string)` (glob, variadic — see below), `Context(ctx)`, `Target(SearchTarget)`, `And(bool)`, `Scope(MatchScope)`, `ToLast(bool)`, `Lowwer(bool)`, `Binary(bool)`, `LineSize(int)`, `TooLargeText(string)`, `MemorySize(int)`, `ThreadSize(int)`, `Seacher(s Searcher)` (note the typo — intentional exported name, not a bug to "fix" silently). `LineSize`/`MemorySize`/`ThreadSize` reject values `<= 0` with an error from `Search()`.
   - `Exclude(patterns...)` (`Arguments.ExcludePatterns`) is checked in `sendPath` against every entry's base name (via `path.Match`) *before* `Pattern`'s include-filter and before recursing. A matching directory is pruned outright (never recursed into — this is a traversal-time skip, not a post-hoc filter, so e.g. `kue.Exclude("node_modules")` avoids walking that subtree at all rather than just hiding its results), and a matching file is skipped the same way. Unlike `Pattern`, `Exclude` is variadic (each argument is one glob pattern, no `;`-splitting) since — unlike `Pattern` — nothing needs to pass it through as a single raw CLI-flag string yet. Like `Pattern`, repeated `Exclude(...)` calls replace rather than accumulate. See `TestExcludeSearch`.
   - Both `Directories` and `FS` are additive (repeated/combined calls append to `Arguments.FSs` rather than replacing it), so multiple OS directories and/or arbitrary `fs.FS` roots can be searched together in one call. `Arguments.FSs` holds `[]fsRoot{fsys fs.FS, root string}` pairs: `Directories(dirs...)` resolves each `dirs[i]` to an absolute path via `filepath.Abs`, wraps it with `os.DirFS`, and uses that absolute path as `root`; `FS(name, fsys)` uses `fsys` directly with the caller-supplied `name` as `root`. This `root` ends up on `Result.Root`, letting callers tell which root (which `Directories` entry or which `FS` call) a hit came from — useful once you combine multiple roots, since two roots can otherwise produce identical `RelativePath`s. See `TestFSOption` and `TestDirectoriesAndFSRootsCombine`.
   - Only `fs.FS`'s `Open` is required from a custom root; `sendPath` lists directories via the `fs.ReadDir(fsys, name)` package helper (not the narrower `fs.ReadDirFS` interface), so any `fs.FS` implementation works — `embed.FS`, `testing/fstest.MapFS`, archive/zip filesystems, etc. — not just `os.DirFS`.

3. **Path traversal** (`sendPath` in `kue.go`) walks each root `fs.FS` (optionally recursive) via `fs.ReadDir`, applies glob patterns via `path.Match`, and streams matching file paths into an internal channel (`pathSet`, which now also carries the `root` label through to `Result.Root`).

4. **Concurrency control**: a `golang.org/x/sync/semaphore.Weighted` bounds concurrent file reads to `Arguments.threadSize` (defaults to `GOMAXPROCS/2`), and `golang.org/x/sync/errgroup` supervises the worker goroutines that each open a file and hand it to the `Searcher`. `Search()` derives `ctx` from `errgroup.WithContext(args.Ctx)` and threads it everywhere a goroutine could otherwise block forever on a cancelled search: `sendPath`'s sends to the internal path channel, the worker's sends to `rec.ErrCh`/`rec.ResultCh`, and semaphore acquisition are all raced against `ctx.Done()` via `select`; the file `io.Reader` handed to the `Searcher` is wrapped in `ctxReader` (checks `ctx.Err()` before every `Read`) so an in-flight scan also aborts promptly. See `TestContextCancellationDoesNotLeakGoroutines`.

5. **`Searcher` interface** (`searcher.go`): `Init(*Arguments) error` + `Search(io.Reader) (*Result, error)`. `defaultSearcher` is the built-in implementation — a streaming scanner (`scanner` type) that reads into a fixed-size buffer (`Arguments.memorySize`), locates newlines and null bytes via `bytes.IndexByte`, matches each search word via `bytes.Index` against pre-converted `[]byte`s (`scanner.words`), detects binary files (null byte), and truncates long lines to `Arguments.LineSize` with a `TooLargeText` suffix. Custom searchers can be plugged in via `Seacher(s)`.
   - Multiple `Words` and `kue.And(bool)` are implemented: with `And(false)` (default) a line matches if *any* word occurs in it (OR); with `And(true)` matching is additionally gated by `kue.Scope`. There's no separate "Or" option/flag — OR is simply the default when `And` is false and multiple `Words` are given.
   - `kue.Scope(kue.ScopeLine | kue.ScopeFile)` (default `ScopeLine`) controls what unit `And` is evaluated against for content search: `ScopeLine` requires all Words on the same line; `ScopeFile` requires all Words to occur *somewhere* in the file (possibly different lines) before any lines are reported. Under `ScopeFile`, `scanner` (searcher.go) buffers candidate lines (`scanner.pending`) and tracks per-word first-sighting (`scanner.seen`) until every word has been seen at least once (`scanner.scopeMatched`), then flushes the buffered lines into `Result` — so a file that never satisfies the file-wide AND yields zero lines even if individual words matched some lines. `Scope` only affects `And`; OR behavior is identical under both scopes. `TargetFileName` search always matches against the whole name regardless of `Scope` (no line concept there).
   - `kue.ToLast(bool)` (default `true`) controls whether a file is scanned to completion after a match: `true` collects every matching line, `false` stops scanning that file as soon as the first line matches.
   - `kue.Lowwer(bool)` (default `false`) enables case-insensitive matching, but **only for ASCII letters**: `toLowerASCII` (searcher.go) lowercases `A-Z` byte-for-byte and leaves everything else (including multi-byte UTF-8) untouched, so positions found in the lowercased copy line up exactly with the original buffer used to build `Line.Line` (preserving original casing in results). This sidesteps the byte-length mismatches full Unicode case-folding (`bytes.ToLower`) could introduce. Filename search (`searchFileName` in kue.go) instead uses `strings.ToLower` since it only needs an existence check, not position alignment.
   - `Arguments.Target` (`kue.Target(kue.TargetContent)` / `kue.Target(kue.TargetFileName)`, default `TargetContent`) switches the match target. In `TargetFileName` mode, `search()` in `kue.go` skips opening/reading the file entirely and matches `Words` (respecting `And`/`Lowwer`) against `path.Base(name)` via `searchFileName()` — cheaper than routing through the `Searcher`, but as a result custom `Searcher` implementations don't participate in filename-mode matching.

6. **`Receiver`** (`kue.go`): the async result channel bundle returned to callers — `ResultCh` (`*Result`), `ErrCh`, and `ProgressCh` (ticks every 800ms with file/find/done counts via `*Progress`, whose counters are `atomic.Int64`/`atomic.Int32`). The internal progress-reporting goroutine sends to `ProgressCh` non-blockingly with respect to `Receiver.Close()` — it races the send against `rec.closed` so a caller that never drains `ProgressCh` cannot deadlock `Close()`. Callers must range over `ResultCh`/`ErrCh` until closed and call `rec.Close()` (also closes internally once search completes); draining `ProgressCh` is optional. See `kue_test.go`'s `receiveResults` helper for the expected drain pattern, and `TestCloseDoesNotHangWithoutDrainingProgress` for the non-draining case.
   - `Receiver.Close()` is guarded by `sync.Once` and signals `rec.closed` via `close()` (not a value send). It used to send a value on `rec.closed`, which only one receiver (the progress goroutine) could ever consume; a second `Close()` call racing shortly after the first (e.g. a caller's `defer rec.Close()` firing right after `receiveResults` observes `ResultCh`/`ErrCh` close, but before the first `Close()` call finished) would then block forever with no receiver left. `close()` + `sync.Once` makes `Close()` safe to call any number of times, concurrently or not. See `TestCloseIsSafeToCallConcurrentlyOrTwice`.
   - `Progress.Status` tracks whether path enumeration (directory walking) has finished: `ComplateFind()` sets it once `sendPath` is done producing paths, and `Progress.SearchDone() bool` reads it. While `SearchDone()` is false, `FindPath` (the denominator in `Progress.String()`'s percentage) can still grow, so the percentage is provisional until then. `String()`'s output now includes a `[searching]`/`[search-done]` phase suffix reflecting this.

7. **`Result` / `Line`**: `Result` holds `Root` (which search root the hit came from — see above), `Path`, `RelativePath`, `Binary` flag, and matched `Line`s (`Row`, `Col`, `Line` text); JSON-tagged for the HTTP sample's serialization.
