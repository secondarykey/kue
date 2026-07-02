# kue desktop

A Wails v3 desktop UI for the [`kue`](../../) search library: pick a directory, enter
words to find, and see matching files and lines.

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

- `main.go` — Wails app/window setup; registers `services.SearchService`.
- `services/search_service.go` — the only file that imports both the `kue`
  library and Wails; wraps `kue.Search` for use as a Wails Service.
- `frontend/` — React + TypeScript UI (`src/App.tsx`).
- `frontend/bindings/` — generated JS/TS bindings (committed, regenerate as above).
