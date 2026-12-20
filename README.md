# kue

kue is a small, self-contained Go package for asynchronous, concurrent
file-content search (a grep-like library). It depends only on the standard
library and `golang.org/x/sync` / `golang.org/x/xerrors`, and knows nothing
about any UI.

The programs under `_cmd/` are consumers of this package. Go ignores the
directory because of its `_` prefix:

- `_cmd/httpsample`: a sample HTTP server.
- `_cmd/kue`: a Wails desktop search app with its own `go.mod`.

## Install

```powershell
go get github.com/secondarykey/kue
```

```go
import "github.com/secondarykey/kue"
```

Versions are the repository's `vX.Y.Z` tags. They are shared with the Kue
desktop app in `_cmd/kue`, so a new version may contain only app changes.

## Usage

`Search` starts the search in the background and returns immediately. Drain
`ResultCh` and `ErrCh` until both are closed.

```go
rec, err := kue.Search(
	kue.Directories("./"),
	kue.Words("TODO"),
	kue.Recursion(true),
	kue.Exclude("node_modules", ".git"),
)
if err != nil {
	return err // invalid arguments (e.g. no Directories/FS or Words)
}
defer rec.Close()

resultCh, errCh := rec.ResultCh, rec.ErrCh
for resultCh != nil || errCh != nil {
	select {
	case r, ok := <-resultCh:
		if !ok {
			resultCh = nil
			continue
		}
		for _, l := range r.Lines {
			fmt.Printf("%s:%d: %s\n", r.RelativePath, l.Row, l.Line)
		}
	case e, ok := <-errCh:
		if !ok {
			errCh = nil
			continue
		}
		log.Println(e) // per-file problem (e.g. permission denied); the search goes on
	}
}
```

- **`rec.Close()`** is safe to call any number of times. It is also called
  internally when the search finishes.
- **`rec.ProgressCh`** delivers a `*Progress` about every 800ms. Draining it
  is optional.
- **`rec.Progress`** can be read at any time. It holds atomic counters (`Path`:
  entries seen, `FindPath`: files that passed the filters, `Done`: files
  searched), and `SearchDone()` reports
  whether directory enumeration has finished.
- **Cancelling:** pass `kue.Context(ctx)`. Cancelling `ctx` stops the search
  promptly and closes the channels.

## Arguments (functional options)

`Directories` (or `FS`) and `Words` are required.

| Option | Default | Notes |
| --- | --- | --- |
| `Directories(dirs...)` | — | OS directories to search. Each must exist. Additive, and can be combined with `FS`. |
| `FS(name, fsys)` | — | Any `fs.FS` (`embed.FS`, `fstest.MapFS`, …), reported as `Result.Root = name`. Additive. |
| `Words(words...)` | — | Strings to search for. |
| `Context(ctx)` | `context.Background()` | Cancels the search. |
| `Recursion(bool)` | `false` | Descend into subdirectories. |
| `Include(patterns...)` / `Pattern("a;b")` | none | Glob patterns a *file* must match (see below). `Pattern` is the `;`-separated string form. |
| `Exclude(patterns...)` | none | Glob patterns for files/directories to skip. A matching directory is not descended into. |
| `Target(t)` | `TargetContent` | `TargetFileName` matches `Words` against file names without reading files. |
| `And(bool)` | `false` (OR) | Require all `Words` instead of any. |
| `Scope(s)` | `ScopeLine` | Unit for `And` in content search: `ScopeLine` = same line, `ScopeFile` = anywhere in the file. |
| `ToLast(bool)` | `true` | `false` stops scanning a file at its first match. |
| `Lowwer(bool)` | `false` | Case-insensitive matching for ASCII letters only. |
| `Binary(bool)` | `false` | Also search files containing a NUL byte. |
| `LineSize(n)` | `256` | Bytes of a matching line kept before truncation. Must be > 0. |
| `TooLargeText(s)` | `"...(TooLarge)"` | Suffix appended to a truncated line. |
| `MemorySize(n)` | `64 KiB` | Read buffer size per file. Must be > 0. |
| `ThreadSize(n)` | `GOMAXPROCS/2` (min 1) | Files scanned concurrently. Must be > 0. |
| `Seacher(s)` | built-in scanner | Custom `Searcher` (the name's spelling is part of the API). |

**Glob matching:** `Include` and `Exclude` use `path.Match`. A pattern
matches if it matches either an entry's base name or any trailing part of its
root-relative path, so every pattern works at any depth:

- `Exclude("node_modules")` prunes every `node_modules`.
- `Exclude("pkg/mod")` prunes `.../pkg/mod` wherever it is, but not
  `other/mod`.

Repeated `Include`/`Pattern`/`Exclude` calls replace the earlier patterns.

## Results

- **`Result`** holds `Root` (which `Directories` entry or `FS` name the hit
  came from), `Path` and `RelativePath` (`/`-separated, relative to `Root`),
  `Binary`, and `Lines`.
- **`Line`** holds `Row` (1-based line number) and `Line` (the line text,
  possibly truncated). `Col` is currently always 0.
- **File-name search** (`TargetFileName`) returns one `Line` holding the file
  name.

## Custom searcher

Implement `kue.Searcher` and pass it with `kue.Seacher(s)`:

```go
type Searcher interface {
	Init(*kue.Arguments) error
	Search(io.Reader) (*kue.Result, error)
}
```

`Search` receives each file's content. The reader aborts with an error once
the search's context is cancelled. `TargetFileName` searches don't call the
`Searcher`.

## Logging

The package logs through `log/slog`'s default logger, and only at Debug level
for routine events. With the default configuration a normal search prints
nothing. Per-file errors are delivered on `ErrCh`, not logged.

## License

kue is released under the [MIT License](LICENSE). The third-party software it
uses, including what a built Kue desktop app contains, is listed with its
licenses in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
