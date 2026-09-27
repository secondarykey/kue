# Adding a search option to the desktop app

A search condition travels through five layers. Missing one usually fails
**silently** (the option is saved but never reaches `kue`, or a stale binding
calls the wrong Go method), so work through the whole list.

Background: `AGENTS.md` (library) and `_cmd/kue/AGENTS.md` (desktop app).

## 1. Library (`argument.go`) — only if the option is new to `kue`

- Add the field to `Arguments` and its default to `defaultArguments()`.
- Add a functional option `func Xxx(v T) Argument`. Reject invalid values by
  returning an error (as `LineSize`/`MemorySize`/`ThreadSize` do for `<= 0`)
  rather than clamping silently.
- Implement the behavior (`kue.go` for traversal/filename search,
  `searcher.go` for content scanning) and add a `TestXxx` in `kue_test.go`.
- Document it in the repo-root `AGENTS.md` (Architecture → Functional options).

## 2. Persisted preset (`_cmd/kue/internal/settings/settings.go`)

- Add the field to `settings.Preset` with a camelCase `json` tag.
- **Pick the representation so the zero value means `kue`'s default.** Old
  `presets.json` files decode the new field as its zero value, so if that
  already means "default" no migration is needed. Examples in place:
  - `FirstMatchOnly` is stored *inverted* from `kue.ToLast` (default `true`).
  - `LineSize`/`MemorySize`/`ThreadSize` use `0` and `TooLargeText` uses
    `""` for "use `kue`'s default".
- If no zero-value-means-default representation works, bump `storeVersion`
  and add a migration branch in `decodeStore` (see `_docs/add-config-field.md`
  for the pattern), with a case in `repository_test.go`.

## 3. Search RPC (`_cmd/kue/services/search_service.go`)

- Add the same field to `SearchOptions` (it mirrors `settings.Preset`
  field-for-field, plus `Words`).
- Map it onto a `kue.Argument` in `Search`. If `0`/`""` means "default",
  append the argument only when set (`if opts.X > 0 { params = append(...) }`),
  because `kue` rejects out-of-range values.

## 4. Regenerate bindings

From `_cmd/kue/`:

```powershell
wails3 generate bindings -clean=true -ts -i
```

Commit the changes under `frontend/bindings/`. The new field should appear in
both the `Preset` and `SearchOptions` models.

## 5. Frontend

- `SettingsWindow.tsx`:
  - Add the field to `emptyPreset()`, which must list every `Preset` field.
  - Add the control to the preset form. Rarely-used tuning knobs go in the
    collapsed "Advanced" section. New conditions go in the settings window,
    not the main window's search row.
- `MainWindow.tsx`: pass the field through in `runSearch`'s
  `SearchService.Search({...})` call. This is the step that is easiest to
  miss: without it the option is saved but never used.

## 6. Verify

```powershell
go test ./...                     # repo root (library)
cd _cmd/kue; go build ./...; go test ./...
```

Then run `task dev` and check that a preset saved with the new option changes
the search results.
