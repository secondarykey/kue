# AGENTS.md

This file provides guidance to coding agents when working with code in this repository.

## What this is

`kue` is a Go library for asynchronous, concurrent file-content search (grep-like). The root module (`module github.com/secondarykey/kue`, package `kue`, Go 1.21) is the library itself. Two consumers live under `_cmd/` and are excluded from the root module by the `_` prefix (Go ignores directories starting with `_`):

- `_cmd/httpsample` — an HTTP server (`main.go`, `handler.go`) exposing search over SSE-like chunked responses, with a static UI in `_assets`. Part of the root `kue` module (no separate go.mod).
- `_cmd/kue` — a **Wails v3** desktop app (its own `go.mod`, `module kue-desktop`, plus a React+TypeScript `frontend/`) that wraps the root `kue` library as a search UI. **See `_cmd/kue/AGENTS.md`** for its architecture, commands and conventions.

## Task guides

Step-by-step checklists for changes that span several files live in `_docs/`. Read the relevant one before starting:

- `_docs/add-search-option.md` — exposing a new (or existing) `kue` option in the desktop app, from `argument.go` through presets and the settings form.
- `_docs/add-config-field.md` — adding an app-wide setting to the desktop app's `settings.Config`, including when a `storeVersion` bump/migration is needed.
- `_docs/change-window-size.md` — changing the desktop main window's size modes, whose dimensions are duplicated across Go, TSX and CSS.

## Commands

Run all commands from the repo root unless noted.

```powershell
go build ./...          # build the library (root module only; _cmd/kue is a separate module)
go test ./...            # run all tests
go test -run TestSearch . -v         # run a single test
go test -run '^$' -bench . -benchmem .   # run the searcher benchmarks (searcher_bench_test.go)
go vet ./...
```

For the HTTP sample (`-p` is the `;`-separated include pattern, passed straight to `kue.Pattern`):

```powershell
go run ./_cmd/httpsample -port 8888 <dir1> <dir2>
```

For the desktop app's commands, see `_cmd/kue/AGENTS.md`.

## Library independence

`kue` is a small, self-contained search package. The code under `_cmd/` consists of *consumers* of it: a sample server and a desktop UI. Keep the dependency one-way:

- **Imports:** the library imports only the standard library and `golang.org/x/{sync,xerrors}`. It never imports anything under `_cmd/`, and never imports UI or framework packages such as Wails.
- **API design:** the API must make sense without any particular UI. When a consumer needs something, add it only if it's a generic search capability (like `Include`, `Result.Root` or `Context`), with a generic name and a test. Presentation, persistence and UI state (presets, window settings, opening files) belong in the consumer.
- **Tests:** library tests must not depend on the repository's own files. Search a `t.TempDir()` tree (`writeTree`/`manyFiles` in `kue_test.go`) or a `testing/fstest.MapFS`, never `"./"`. A test that searches the repo breaks whenever `_cmd/` or a doc changes, and picks up machine-local directories such as `.claude/worktrees/`.
- **Output:** the library must stay quiet by default. See the logging rule below.

## Conventions

- Library code (`kue.go`, `argument.go`, `searcher.go`) logs only via `log/slog`'s default logger — never the standard `log` package — and routine lifecycle messages (search start, enumeration done, receiver close, cancellation) are logged at **Debug**, so a consumer running at Info sees nothing from a normal search. Reserve Warn/Error for genuinely unexpected conditions. Per-file problems are reported to the caller via `Receiver.ErrCh`, not logged. `slog`'s default handler writes to stderr, so stdout stays free for consumers to use as they see fit.
- `README.md` introduces what kue can do; `_docs/reference.md` is the library's user-facing reference (options, defaults, results). Update the reference (and the README example if it is affected) when the public API or a default changes.
- Versions: the library and the desktop app share one `vX.Y.Z` tag sequence at the repo root (made by `_cmd/build.go deploy`; see `_cmd/kue/AGENTS.md`), so a library version can contain only app changes. Breaking library API changes still need the right semver bump.
- The project is MIT-licensed (`LICENSE`). `THIRD_PARTY_NOTICES.md` lists every third-party component that the library depends on or that a built desktop binary contains (Go modules linked per OS, code Wails itself embeds, and the npm packages and icons bundled into the frontend), with full license texts. Update it when a dependency is added, removed or upgraded (`go list -deps` of `_cmd/kue` per `GOOS`, and `npm ls --omit=dev` plus the `react-icons` sets imported in `frontend/src`).

## Architecture

The library's core flow, entirely in the root package (`kue.go`, `argument.go`, `searcher.go`):

1. **`Search(params ...Argument) (*Receiver, error)`** (`kue.go`) is the public entry point. It builds an `*Arguments` struct via the functional-options pattern (each `Argument` is `func(*Arguments) error`), validates it (`Directories` and `Words` are required), and kicks off search asynchronously in a goroutine. It returns immediately with a `*Receiver` the caller drains.

2. **Functional options** (`argument.go`): `Directories(...)`, `FS(name, fsys)`, `Words(...)`, `Recursion(bool)`, `Pattern(string)` / `Include(...string)` (two entry points to the same `Arguments.Patterns` include-filter — `Pattern` is `;`-separated in a single string so a raw CLI flag value like `_cmd/httpsample/main.go`'s `-p` can be passed straight through, `Include` is the variadic list form the desktop app uses; see below), `Exclude(...string)` (glob, variadic — see below), `Context(ctx)`, `Target(SearchTarget)`, `And(bool)`, `Scope(MatchScope)`, `ToLast(bool)`, `Lowwer(bool)`, `Binary(bool)`, `LineSize(int)`, `TooLargeText(string)`, `MemorySize(int)`, `ThreadSize(int)`, `Seacher(s Searcher)` (note the typo — intentional exported name, not a bug to "fix" silently). `LineSize`/`MemorySize`/`ThreadSize` reject values `<= 0` with an error from `Search()`.
   - `Exclude(patterns...)` (`Arguments.ExcludePatterns`) is checked in `sendPath` *before* the `Pattern`/`Include` include-filter and before recursing; a matching directory is pruned outright (never recursed into — a traversal-time skip, not a post-hoc filter) and a matching file is skipped the same way. Both the exclude check and the include-filter share the `globMatch(ptn, n, t)` helper: it first tries `path.Match(ptn, n)` against the entry's base name `n`, then — if that fails — repeatedly tries `path.Match(ptn, t)` against the entry's search-root-relative path `t` (`/`-joined, same value that becomes `Result.RelativePath`), trimming `t`'s leading `/`-segment off one at a time each retry. This makes every pattern depth-independent, whether it's a single name or a multi-segment path suffix: `kue.Exclude("node_modules")` prunes that directory no matter how deep it sits, `kue.Exclude("pkg/mod")` prunes `.../pkg/mod` at *any* depth while leaving an unrelated `other/mod` alone, and likewise `kue.Include("sub/*.txt")` matches `sub/a.txt` and `deep/sub/b.txt` but not `other/a.txt` — since `path.Match` treats `/` in the pattern as a literal separator requiring an exact segment-for-segment match, a plain `path.Match(ptn, t)` without the suffix-trimming retry loop would only match when the pattern's full relative path matched from the search root exactly, not at arbitrary depth. The include-filter applies to files only — directories are always recursed regardless of `Include`, so traversal pruning remains `Exclude`'s job. Repeated `Pattern(...)`/`Include(...)`/`Exclude(...)` calls replace rather than accumulate. See `TestExcludeSearch`, `TestExcludeSearchPathPattern`, `TestExcludeSearchPathPatternAnyDepth`, `TestIncludeSearch`, and `TestIncludeSearchPathPatternAnyDepth`.
   - Both `Directories` and `FS` are additive (repeated/combined calls append to `Arguments.FSs` rather than replacing it), so multiple OS directories and/or arbitrary `fs.FS` roots can be searched together in one call. `Arguments.FSs` holds `[]fsRoot{fsys fs.FS, root string}` pairs: `Directories(dirs...)` resolves each `dirs[i]` to an absolute path via `filepath.Abs`, checks it exists via `os.Stat` (a missing directory makes `Search()` return an error, joined across all bad entries), wraps it with `os.DirFS`, and uses that absolute path as `root`; `FS(name, fsys)` uses `fsys` directly with the caller-supplied `name` as `root`. This `root` ends up on `Result.Root`, letting callers tell which root (which `Directories` entry or which `FS` call) a hit came from — useful once you combine multiple roots, since two roots can otherwise produce identical `RelativePath`s. See `TestFSOption` and `TestDirectoriesAndFSRootsCombine`.
   - Only `fs.FS`'s `Open` is required from a custom root; `sendPath` lists directories via the `fs.ReadDir(fsys, name)` package helper (not the narrower `fs.ReadDirFS` interface), so any `fs.FS` implementation works — `embed.FS`, `testing/fstest.MapFS`, archive/zip filesystems, etc. — not just `os.DirFS`.

3. **Path traversal** (`sendPath` in `kue.go`) walks each root `fs.FS` (optionally recursive) via `fs.ReadDir`, applies exclude then include glob patterns via the shared `globMatch` helper, and streams matching file paths into an internal channel (`pathSet`, which also carries the `root` label through to `Result.Root`).

4. **Concurrency control**: a `golang.org/x/sync/semaphore.Weighted` bounds concurrent file reads to `Arguments.threadSize` (defaults to `GOMAXPROCS/2`), and `golang.org/x/sync/errgroup` supervises the worker goroutines that each open a file and hand it to the `Searcher`. `Search()` derives `ctx` from `errgroup.WithContext(args.Ctx)` and threads it everywhere a goroutine could otherwise block forever on a cancelled search: `sendPath`'s sends to the internal path channel, the worker's sends to `rec.ErrCh`/`rec.ResultCh`, and semaphore acquisition are all raced against `ctx.Done()` via `select`; the file `io.Reader` handed to the `Searcher` is wrapped in `ctxReader` (checks `ctx.Err()` before every `Read`) so an in-flight scan also aborts promptly. See `TestContextCancellationDoesNotLeakGoroutines`.

5. **`Searcher` interface** (`searcher.go`): `Init(*Arguments) error` + `Search(io.Reader) (*Result, error)`. `defaultSearcher` is the built-in implementation — a streaming scanner (`scanner` type) that reads into a fixed-size buffer (`Arguments.memorySize`), locates newlines and null bytes via `bytes.IndexByte`, matches each search word via `bytes.Index` against pre-converted `[]byte`s (`scanner.words`), detects binary files (null byte), and truncates long lines to `Arguments.LineSize` with a `TooLargeText` suffix. Custom searchers can be plugged in via `Seacher(s)`.
   - Multiple `Words` and `kue.And(bool)` are implemented: with `And(false)` (default) a line matches if *any* word occurs in it (OR); with `And(true)` matching is additionally gated by `kue.Scope`. There's no separate "Or" option/flag — OR is simply the default when `And` is false and multiple `Words` are given.
   - `kue.Scope(kue.ScopeLine | kue.ScopeFile)` (default `ScopeLine`) controls what unit `And` is evaluated against for content search: `ScopeLine` requires all Words on the same line; `ScopeFile` requires all Words to occur *somewhere* in the file (possibly different lines) before any lines are reported. Under `ScopeFile`, `scanner` (searcher.go) buffers candidate lines (`scanner.pending`) and tracks per-word first-sighting (`scanner.seen`) until every word has been seen at least once (`scanner.scopeMatched`), then flushes the buffered lines into `Result` — so a file that never satisfies the file-wide AND yields zero lines even if individual words matched some lines. `Scope` only affects `And`; OR behavior is identical under both scopes. `TargetFileName` search always matches against the whole name regardless of `Scope` (no line concept there).
   - `kue.ToLast(bool)` (default `true`) controls whether a file is scanned to completion after a match: `true` collects every matching line, `false` stops scanning that file as soon as the first line matches.
   - `kue.Lowwer(bool)` (default `false`) enables case-insensitive matching, but **only for ASCII letters**: `toLowerASCII` (searcher.go) lowercases `A-Z` byte-for-byte and leaves everything else (including multi-byte UTF-8) untouched, so positions found in the lowercased copy line up exactly with the original buffer used to build `Line.Line` (preserving original casing in results). This sidesteps the byte-length mismatches full Unicode case-folding (`bytes.ToLower`) could introduce. Filename search (`searchFileName` in kue.go) instead uses `strings.ToLower` since it only needs an existence check, not position alignment.
   - `Arguments.Target` (`kue.Target(kue.TargetContent)` / `kue.Target(kue.TargetFileName)`, default `TargetContent`) switches the match target. In `TargetFileName` mode, `search()` in `kue.go` skips opening/reading the file entirely and matches `Words` (respecting `And`/`Lowwer`) against `path.Base(name)` via `searchFileName()` — cheaper than routing through the `Searcher`, but as a result custom `Searcher` implementations don't participate in filename-mode matching.

6. **`Receiver`** (`kue.go`): the async result channel bundle returned to callers — `ResultCh` (`*Result`), `ErrCh`, and `ProgressCh` (ticks every 800ms with file/find/done counts via `*Progress`, whose counters are `atomic.Int64`/`atomic.Int32`). The internal progress-reporting goroutine sends to `ProgressCh` non-blockingly with respect to `Receiver.Close()` — it races the send against `rec.closed` so a caller that never drains `ProgressCh` cannot deadlock `Close()`. Callers must range over `ResultCh`/`ErrCh` until closed and call `rec.Close()` (also closes internally once search completes); draining `ProgressCh` is optional. See `kue_test.go`'s `receiveResults` helper for the expected drain pattern, and `TestCloseDoesNotHangWithoutDrainingProgress` for the non-draining case.
   - `Receiver.Close()` is guarded by `sync.Once` and signals `rec.closed` via `close()` (not a value send). It used to send a value on `rec.closed`, which only one receiver (the progress goroutine) could ever consume; a second `Close()` call racing shortly after the first (e.g. a caller's `defer rec.Close()` firing right after `receiveResults` observes `ResultCh`/`ErrCh` close, but before the first `Close()` call finished) would then block forever with no receiver left. `close()` + `sync.Once` makes `Close()` safe to call any number of times, concurrently or not. See `TestCloseIsSafeToCallConcurrentlyOrTwice`.
   - `Progress.Status` tracks whether path enumeration (directory walking) has finished: `ComplateFind()` sets it once `sendPath` is done producing paths, and `Progress.SearchDone() bool` reads it. While `SearchDone()` is false, `FindPath` (the denominator in `Progress.String()`'s percentage) can still grow, so the percentage is provisional until then. `String()`'s output includes a `[searching]`/`[search-done]` phase suffix reflecting this.

7. **`Result` / `Line`**: `Result` holds `Root` (which search root the hit came from — see above), `Path`, `RelativePath`, `Binary` flag, and matched `Line`s (`Row`, `Col`, `Line` text); JSON-tagged for the HTTP sample's serialization.
