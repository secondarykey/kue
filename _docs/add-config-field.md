# Adding an app-wide setting (`settings.Config`)

`settings.Config` holds desktop-app settings that aren't tied to any preset,
such as `AlwaysOnTop`, `OpenCommand`, `Transparent` and `WindowSize`. If the
setting belongs to a search, it's a preset field instead: see
`_docs/add-search-option.md`.

Background: `_cmd/kue/AGENTS.md`, sections "Settings persistence" and
"Frontend".

## 1. Decide whether a schema bump is needed

The invariant is that **`Repository.Load` always returns a fully populated
`Config`**, so callers never special-case a zero value. Older `presets.json`
files decode a new field as its zero value. Choose one of these:

- **Zero value already means the default** (e.g. `OpenCommand` `""` = OS
  default, `WindowSize` `""` = `"big"`): no bump is needed. Readers must
  treat the zero value as the default. For example, `normalizeSizeMode` in
  `MainWindow.tsx` and `main.go`'s `switch` both fall through to `big`.
- **Default is non-zero** (e.g. `Transparent` defaults to `true`): bump
  `storeVersion` in `internal/settings/repository.go` and add a branch in
  `decodeStore` that fills the field in for files at the previous version.
  Follow the existing v3 → v4 `Transparent` branch, and update the
  `storeVersion` doc comment. Also check that the older branches (v2, v1)
  still end up with a full `Config`. They use `DefaultConfig()`, so they do
  as long as step 2 is done.

## 2. Go

- `internal/settings/settings.go`: add the field with a camelCase `json` tag
  and a doc comment, and set its default in `DefaultConfig()`.
- `internal/settings/repository_test.go`: if you bumped the version, add a
  case that loads a previous-version file and checks the filled-in value.
- If Go must apply the setting immediately (as with `AlwaysOnTop` on both
  windows), do it in `SettingsService.SaveConfig`. If it matters at window
  creation, read it in `main.go` (main window) or `SettingsService.OpenWindow`
  (settings window). Otherwise, let the frontend apply it off the
  `settings:changed` event, as `Transparent`/`WindowSize` do.

## 3. Regenerate bindings

From `_cmd/kue/`:

```powershell
wails3 generate bindings -clean=true -ts -i
```

Commit `frontend/bindings/`.

## 4. Frontend: defaults are duplicated here

- `SettingsWindow.tsx`: add the field to `defaultConfig`, which must match
  Go's `DefaultConfig()`, and add a control to the **General** tab.
  Checkboxes and radios save optimistically via `saveConfigPatch`. Text
  inputs save on blur/Enter, like Open command. There is no Save button.
- If the setting changes the main window's appearance, follow `Transparent`
  and `WindowSize`:
  - `App.tsx`: seed a `data-*` attribute on `<html>` with the default, so the
    first paint doesn't flash.
  - `MainWindow.tsx`: re-stamp the attribute in `applyWindowConfig`, which
    runs on load and on every `settings:changed` event.
  - `frontend/public/style.css`: key the CSS on
    `:root[data-window="main"][data-xxx="..."]`.

## 5. Verify

```powershell
cd _cmd/kue; go test ./...; go build ./...
```

Then run `task dev` and check that:

- the setting applies live in both windows and survives a restart;
- an existing `presets.json` from before the change loads with the intended
  default.
