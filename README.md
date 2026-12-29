# kue

Find which files contain a word, and see the matching lines as they are found. kue is a grep-like search you can use in two ways: as a **desktop app**, or as a **Go library** inside your own program.

<!-- Image wanted: the Kue desktop app showing search results (use a public source tree) -->

## What you can do

- **Search many files quickly.** Files are read concurrently, and results arrive while the search is still running
- **Narrow it down.** Include or exclude files with patterns, and prune whole directories such as `node_modules`
- **Combine words.** Match any of the words, or all of them on the same line or anywhere in the file
- **Search by file name** as well as by content
- **Keep it responsive.** Watch the progress, and cancel at any time
- **Search more than the disk.** Any Go `fs.FS`, such as embedded files, works too

With the desktop app you can also save searches as presets and open a file straight from its result.

## Use the desktop app

The app lives in [`_cmd/kue`](_cmd/kue/), a Wails app with its own `go.mod`. Its [README](_cmd/kue/README.md) explains how to build it.

## Use the library

```powershell
go get github.com/secondarykey/kue
```

Versions are the repository's `vX.Y.Z` tags. They are shared with the Kue
desktop app in `_cmd/kue`, so a new version may contain only app changes.

`Search` starts the search in the background and returns immediately. Drain
`ResultCh` and `ErrCh` until both are closed.

```go
import "github.com/secondarykey/kue"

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

It depends only on the standard library and `golang.org/x/sync` /
`golang.org/x/xerrors`, and knows nothing about any UI.
[`_cmd/httpsample`](_cmd/httpsample/) is a sample HTTP server built on it.

## More

- [Library reference](_docs/reference.md) — every option and its default, results, cancelling, custom searchers, logging

## License

kue is released under the [MIT License](LICENSE). The third-party software it
uses, including what a built Kue desktop app contains, is listed with its
licenses in [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).
