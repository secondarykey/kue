# AGENTS.md — kue desktop app

Guidance for coding agents working under `_cmd/kue/`. The repo-root `AGENTS.md` covers the `kue` library this app wraps; read it too when a change touches library behavior.

## What this is

A **Wails v3** desktop app (its own `go.mod`, `module kue-desktop`, Go 1.26, plus a React+TypeScript `frontend/`) that wraps the root `kue` library as a search UI. Its `go.mod` requires the root library `github.com/secondarykey/kue` with `replace github.com/secondarykey/kue => ../..`, so the app always builds against the library in the same checkout. The app's own module stays `kue-desktop` (nothing imports it); the binding generator names output directories after Go package paths, so the app's bindings are under `frontend/bindings/kue-desktop/` and the library's types (`Result`, `Line`) under `frontend/bindings/github.com/secondarykey/kue/`.

Layout, per the "Wails dependency stays in `_cmd/`" convention:

- `services/` — the only Wails-aware Go code, bound as Wails Services in `main.go`:
  - `SearchService` (`search_service.go`) — the only file that imports both `kue` and `github.com/wailsapp/wails/v3`.
  - `SettingsService` (`settings_service.go`) — presets, app-wide `Config`, the settings window.
  - `OpenService` (`open_service.go`) — opens a result's file.
  - `AppService` (`app_service.go`) — app info for the frontend (`Version()`).
- `internal/` — Wails-free logic: `settings` (persistence), `opener` (launching external programs).
- `frontend/src/` — `App.tsx` (router + window-global behaviors), `MainWindow.tsx`, `SettingsWindow.tsx`; styles in `frontend/public/style.css`.

## Task guides

Changes that span Go, bindings, TSX and CSS have checklists in the repo-root `_docs/` — read the relevant one first:

- `_docs/add-search-option.md` — a new search condition (`kue` option → `SearchOptions` → `settings.Preset` → settings form).
- `_docs/add-config-field.md` — a new app-wide setting on `settings.Config`, including when a `storeVersion` bump/migration is needed.
- `_docs/change-window-size.md` — the main window's size modes, whose dimensions are duplicated across `main.go`, `MainWindow.tsx` and `style.css`.

## Commands

Run from `_cmd/kue/` (requires the `wails3` CLI — CLI, Go module `github.com/wailsapp/wails/v3` and npm `@wailsio/runtime` are all pinned to the same version, `v3.0.0` at the time this was written; when upgrading, move all three together and pin `@wailsio/runtime` with `--save-exact`):

```powershell
go build ./...
task dev                                # dev mode with hot reload (runs `wails3 dev -config ./build/config.yml -port 9245`)
task build                              # production build for the current OS (task package for a packaged build)
wails3 generate bindings -clean=true -ts -i   # regenerate frontend/bindings/ after changing services/*.go (matches build/Taskfile.yml's flags)
```

Build config lives in `build/config.yml`, and the build/dev/package tasks are defined in `Taskfile.yml` (which includes `build/Taskfile.yml` and the per-OS `build/<os>/Taskfile.yml`; requires the `task` CLI). `wails3 dev -config ./build/config.yml` and `wails3 generate bindings` also work standalone without `task`.

### Version, app info and local deploy (`_cmd/build.go`)

There is no CI build; releases are local. Version bumps, build info, local installs and release zips all go through `_cmd/build.go` (the wails3 skill's standard; standard library only, `//go:build ignore`). Run it from the repo root (it moves there itself when run elsewhere):

```powershell
go run ./_cmd/build.go version -all     # current version, whether v<version> is tagged, and where versionup goes
go run ./_cmd/build.go versionup        # bump (patch +1 if v<version> is tagged), sync build info, commit only those files; no tag
go run ./_cmd/build.go versionup minor  # or major / x.y.z
go run ./_cmd/build.go sync             # sync build info to the version file without bumping (no commit)
go run ./_cmd/build.go check            # verify the build info matches the version file
go run ./_cmd/build.go install          # wails3 build LOCAL=true -> stop a running kue -> copy bin/* to DEPLOY_DEST (shows <next>+Local)
go run ./_cmd/build.go deploy           # release: versionup -> wails3 build -> stop -> copy -> tag v<version> (not pushed)
go run ./_cmd/build.go dist             # release zip in dist/ (with LICENSE and THIRD_PARTY_NOTICES.md)
go run ./_cmd/build.go audit            # npm audit fix, committing only package.json / package-lock.json (-check: look only)
```

- **Single source of truth:** `_cmd/kue/version`. `versionup`/`sync` copy it to `build/config.yml`, `frontend/package.json` and `package-lock.json`, then run `wails3 update build-assets -name kue -binaryname kue` to regenerate the platform files (`build/windows/info.json`, `Info.plist`, …). Never edit the version file by hand without running `sync`.
- **Tags:** `ciTags = false` in `build.go`, so only `deploy` tags, and only after building and copying succeeded (a failed deploy leaves no tag; rerun `deploy` without arguments to retry the same version). `versionup` never tags: a tag would make the next `install` embed the version after it. Tags are not pushed by `build.go`.
- **One version line for app and library (decided):** the `v<version>` tags sit at the repo root, so once pushed, the Go module proxy also serves them as versions of the library `github.com/secondarykey/kue`. That is intended: app and library share one `vX.Y.Z` sequence, and a library version may contain no library change. Do not introduce a separate tag prefix for the app. Library API changes still follow semver through this shared version (breaking change → minor bump while `v0`, major from `v1`).
- **`deploy` needs a clean tree** (tracked files), so the tagged commit matches what was built. If `wails3 build` rewrote `package-lock.json`, `versionup`/`audit` stop: commit it if intended, otherwise `git checkout -- <path>`.
- **License files ship with the binary:** `install`, `deploy` and `dist` copy `bundleFiles` (the repo-root `LICENSE` and `THIRD_PARTY_NOTICES.md`) into `bin/` after building, so they land next to the exe in `DEPLOY_DEST` and in the release zip. A missing file stops the build.
- **Worktrees:** `install`, `deploy`, `dist` and `audit` refuse to run in a git worktree (`wails3 build`/npm replace the `frontend/node_modules` junction with a real directory). Run them in the main checkout.
- **`_cmd/local.env`** (gitignored, at the repo root's `_cmd/`; a worktree falls back to the main checkout's) holds personal values as `KEY=VALUE`:

  ```
  DEPLOY_DEST=D:/Program Files/kue
  ```

  `install`/`deploy` copy to `-dest <dir>` > `DEPLOY_DEST_KUE` > `DEPLOY_DEST`, and fail before building if none is set.
- **Showing the version:** `main.go` embeds the version file (`//go:embed version`), and `build/<OS>/Taskfile.yml`'s `build:native` adds `-X main.buildVersion/buildLabel/buildCommit` from `go run ./_cmd/build.go ldflags`. `displayVersion()` shows `<next>+DEV` under `wails3 dev`, `<next>+Local` for `install` (`LOCAL=true`), and the plain version for any other build (`deploy`, `dist`, plain `wails3 build`); `<next>` is patch +1 when `v<version>` is already tagged, otherwise the version itself. The commit is only logged at startup. The version appears in the main window's title (`Kue <version>`, visible in Alt+Tab and the taskbar preview) and on the settings window's General tab, via `AppService.Version()`. `wails3 update build-assets` doesn't touch the Taskfiles; if they're ever regenerated (e.g. a Wails upgrade), re-add `BUILD_INFO`/`LDFLAGS`.
- **`-name`/`-binaryname`** aren't read from `config.yml` (omitting them expands to `""`); `build.go` always passes them from its `apps` table (`Name`/`Product`, both `kue` here — see below).
- **Display name vs identifier:**
  - The product name `Kue` is used in `config.yml`'s `productName`/`description` (`description` is what the Windows taskbar and Task Manager show), `Options.Name`, the window titles and `index.html`'s `<title>`.
  - The identifier `kue` is used for the binary/process name, `APP_NAME`, `-name`/`-binaryname` (`-name` becomes NSIS's `INFO_PROJECTNAME`, the install directory name; `Product` in `build.go`'s `apps` is therefore `kue`), `productIdentifier` (`com.secondarykey.kue`) and the settings directory (`%AppData%\kue`).
  - Never rename the identifier when changing the display name. That would orphan saved presets and break the deploy path.

**Bindings:** `frontend/bindings/` is generated output, committed (not gitignored) so the app builds without regenerating. Regenerate it after any signature/type change in `services/` (including `settings.Preset`/`settings.Config`, which appear in service signatures), since the generated JS/TS calls Go methods by a hash ID derived from the package/method signature, and a stale binding fails silently (wrong ID) rather than erroring.

## Search streaming (`SearchService`)

`SearchService.Search(opts)` does **not** block until the search finishes and return all results in one RPC response — a search over a large enough tree (no `kue.Exclude`/`kue.Pattern` narrowing, e.g. an entire drive or a directory containing a `node_modules` or Go module cache) can find far more than is practical to marshal back in one response, which from the frontend looks indistinguishable from a hang. Instead:

- `Search` starts `kue.Search(...)` with a cancellable `context.Context` and returns almost immediately (after `kue.Search`'s own argument validation).
- A background goroutine (`SearchService.stream`) drains `ResultCh`/`ErrCh`/`ProgressCh` and re-emits each as a Wails event:
  - `search:result` — one `*kue.Result` per match.
  - `search:progress` — `ProgressEvent`, roughly every 800ms (`kue`'s own progress-tick interval), plus one final snapshot built from `Receiver.Progress`'s atomic counters after the channels close, since `kue` itself never sends a tick at completion and a search finishing inside the first 800ms would otherwise report no progress at all.
  - `search:done` — `DoneEvent{Cancelled}` once finished.
- `stream` drains `ResultCh` and `ErrCh` until *both* are closed (nil-ing each case as it closes) — they close together but `ResultCh` is buffered, so exiting on whichever closes first could drop buffered tail results. Per-file errors are logged via `slog`, not surfaced.
- Event names/payload types are declared as constants/structs in `search_service.go` and registered via `application.RegisterEvent[...]` in `main.go`'s `init()` so the binding generator emits typed JS/TS event data (`frontend/bindings/.../eventdata.d.ts` augments `@wailsio/runtime`'s `CustomEvents`).
- `SearchService.Cancel()` stops whatever search is currently running; starting a new `Search()` call also cancels any search already in progress (single in-flight search at a time, guarded by a mutex around the stored `context.CancelFunc`).

`SearchOptions` mirrors `settings.Preset` field-for-field (plus `Words`, the only per-search input, split on whitespace): `Directories []string` → `kue.Directories(...)`, `Include`/`Exclude []string` (glob lists) → `kue.Include(...)`/`kue.Exclude(...)`, `IgnoreCase`/`FileNameOnly` → `kue.Lowwer(...)`/`kue.Target(...)`, `And`/`ScopeFile` → `kue.And(...)`/`kue.Scope(...)`, `Binary` → `kue.Binary(...)`. Two mapping subtleties:

- `FirstMatchOnly` is stored *inverted* from `kue.ToLast` so that a zero-value Preset means kue's defaults (`kue.ToLast(!opts.FirstMatchOnly)`).
- `LineSize`/`MemorySize`/`ThreadSize`/`TooLargeText` are only appended to the argument list when `> 0` / non-empty (kue rejects `<= 0`; 0/"" means "use kue's default").

## Settings persistence (`internal/settings`, `SettingsService`)

`internal/settings/` (no Wails dependency) persists named presets **and the app-wide `Config`** as JSON under `os.UserConfigDir()/kue/presets.json`: `settings.Store{Version, Presets, LastUsed, Config}` at `storeVersion = 4` (stamped by `Save` itself). Words is deliberately per-search input, never saved.

- `settings.Config` holds settings not tied to any preset: `AlwaysOnTop`, `OpenCommand` ("" = OS default), `Transparent`, and `WindowSize` ("" = "big"). `DefaultConfig()` is `{AlwaysOnTop: true, Transparent: true, WindowSize: "big"}`.
- Invariant: **`Load` always returns a fully populated `Config`** (fields whose zero value already means "default", like `OpenCommand`/`WindowSize`, need no version bump when added).
- `Repository.Load()` migrates transparently and never writes back (the next `Save` persists the new format):
  - a version-less `presets.json` (v1: single `Directory string`, space-separated `Exclude string`) is probed via its missing `version` field and converted;
  - v2 (pre-`Config`) gets `DefaultConfig()`;
  - v3 (pre-`Transparent`, when the transparent look was unconditional) keeps its stored Config but gets `Transparent = true`;
  - if `presets.json` doesn't exist but the pre-preset `lastsearch.json` does, its Directory/Exclude become a single `"default"` preset.
  - See `internal/settings/repository_test.go`.
- The repo is built once in `main.go` (which also reads `Config` before creating the main window — `AlwaysOnTop` and the per-`WindowSize` initial dimensions come from it) and passed to `services.NewSettingsService(repo)` and `services.NewOpenService(repo)` (`SearchService` doesn't touch persistence). `repo` may be `nil` (if `os.UserConfigDir()` fails) and every method degrades gracefully (no-op persistence, `DefaultConfig()` fallbacks) — persistence is a convenience, not a hard requirement.

`SettingsService` exposes:

- `Store()`.
- `SavePreset(originalName, p)` — empty `originalName` = create, non-empty = replace/rename; name collisions error.
- `DeletePreset(name)` — reassigns `LastUsed`.
- `SetLastUsed(name)` — persistence only, no event.
- `SaveConfig(cfg)` — applies `AlwaysOnTop` to both windows immediately (the main window is handed over via `SetMainWindow` from `main.go` since it doesn't exist yet when the service is constructed), then persists and emits `settings:changed`; `Transparent`/`WindowSize` are applied by the frontend off that event.
- `OpenWindow()` — mutex-guarded singleton for `/?window=settings`; `Focus()` if already open; `AlwaysOnTop` follows the current Config; placed on the screen nearest the main window via `ScreenNearestDipRect` → `WebviewWindowOptions.Screen`, since the default centers on the primary display.

`SavePreset`/`DeletePreset`/`SaveConfig` emit `settings:changed` with the updated `settings.Store` as payload (registered in `main.go`'s `init()` like the search events), and every open window updates from that event rather than refetching.

## Opening results (`OpenService`, `internal/opener`)

`OpenService.OpenResult(root, relativePath)` (a `kue.Result`'s `Root`/`RelativePath`) builds the full OS path with `filepath.Join(root, filepath.FromSlash(rel))` and hands it to `internal/opener.Open(fullPath, cfg.OpenCommand)`: an empty command falls back to the OS default (`explorer`/`open`/`xdg-open` per GOOS), a non-empty one is split by the double-quote-aware `splitCommand` (so `"C:\Program Files\...\Code.exe" -g` works) with the path appended as the last argument, and the process is only `Start()`ed, never waited on — `explorer` can exit non-zero on success, so the exit code is not a reliable signal. See `internal/opener/opener_test.go`.

## Frontend

### Routing and window-global behavior (`App.tsx`)

- Routes on a URL query: `/?window=settings` renders `SettingsWindow`, anything else `MainWindow` — the Wails v3 multi-window pattern where every window shares the one bundle.
- Stamps three data attributes on `<html>` that `public/style.css` keys its per-window rules on: `data-window` (`main`/`settings`), `data-transparent` and `data-size` (seeded with the `Config` defaults so the first paint doesn't flash; `MainWindow` re-stamps the latter two from the persisted `Config` on load and on every `settings:changed` event, which is what makes the appearance toggles apply live).
- **F12 opens DevTools.** There is no right-click menu — the browser-native context menu is disabled in `main.go`, closing has its own button, minimizing is left to the OS.
- **IME (TSF) focus-loss workaround:** on Windows, WebView2 can lose the IME context when a window is deactivated and reactivated, and refocusing the *same* element doesn't rebuild it. Both windows hook `events.Windows.WindowSetFocus` in Go (`events.Common.WindowFocus` never fires on Windows) and emit `window:focus` (`services.EventWindowFocus`), which `App.tsx` answers — only in the window that `document.hasFocus()` — by bouncing focus through an off-screen hidden input and back (restoring the selection, skipped mid-composition and for non-text fields, and not if focus moved elsewhere meanwhile). The relay input must not be `readOnly`: since Wails v3.0.0 refocuses the WebView on every activation, focusing a readOnly field leaves IME disabled on the field focus returns to.

### Main window (`MainWindow.tsx`)

- The search row reads as one control: the preset `<select>` is absolutely overlaid on the search input's **left** edge (mirroring the clear/search buttons overlaid on the right; `appearance: none` with a background-SVG chevron), and a stacked close (✕) / settings (gear) button pair sits beside it (side-by-side instead of stacked in `small` mode, where a half-height button would be too small to hit). Every other search condition lives in named presets edited in the settings window.
- Frameless dragging is the left-only `.app` padding strip (`--app-pad-left`; `body { --wails-draggable: drag }` with `no-drag` on all interactive elements) plus the transparent gaps — the controls sit flush against the other three window edges.
- `runSearch` expands the selected preset into `SearchService.Search({Directories, Words, ...})` and returns without results; results/progress accumulate in React state via a `useEffect`-mounted `Events.On('search:result'/'search:progress'/'search:done', ...)` subscription (mounted once for the app's lifetime), and the search button becomes a Cancel button while `searching`.
- The results summary (`N/M files (K lines)`) is a plain-text clickable line with a rotating `>` caret that folds the result list away and back (window shrinks to search row + summary); a `hasSearched` flag (cleared by the clear button) keeps it visible after a zero-hit search, whose still-expanded panel shows a "No matches" hint instead of vanishing.
- Each result row has the same rotating `>` caret, shows the **full OS path** (`joinPath` — display-only, backslash-aware; Go builds the authoritative path), which is a link that opens the file via `OpenService.OpenResult`, plus a copy button that puts the full path on the clipboard (`Clipboard.SetText`, checkmark feedback).
- Lines are only mounted once a file is expanded, and headers are paged 100 at a time via an `IntersectionObserver` sentinel — both to bound DOM size and per-event re-render cost during a running search.

### Main-window geometry

- `WINDOW_SIZES` maps `Config.WindowSize` to compact dimensions (`big` 1000×62, `middle` 760×45, `small` 560×39 — 39 is the practical Windows minimum window height, which `small`'s paddings are sized to fill), duplicated in `main.go`'s startup switch and backed by size-mode CSS variables in `style.css` (`--search-font` etc.; the results text is the same size in every mode, so the shared expanded height stays 760). See `_docs/change-window-size.md`.
- State changes (compact ⇄ collapsed ⇄ expanded, size-mode switches) are animated with eased `SetSize` calls seeded from the *actual* window size (so starting in a non-`big` mode doesn't bounce).
- Manual OS resizing is constrained per state via `SetMinSize`/`SetMaxSize` (a 0 axis = unconstrained in Wails): width is always free (≥320) and the user's chosen width survives state changes (reset only on a size-mode switch), while height is pinned except in the expanded state, where it may shrink to a sliver of list below the summary (collapsed height + 60) and the user-chosen height is reused for the next expand; constraints are loosened while the animation runs.

### Settings window (`SettingsWindow.tsx`)

**Presets / General** tabs (tab switching only hides the preset form, so edits survive).

- **Presets:** preset list + a sectioned form covering the full option surface — a Directories row-list added via `openFile` (`dialogs.ts`, which every native dialog goes through) with `CanChooseDirectories: true` (at least one required to save), Include/Exclude glob row-lists (a shared in-file `ListEditor` component), the Recursive/IgnoreCase/FileNameOnly checkboxes, match options (AND checkbox gating a Same line / Same file scope radio, first-match-only, binary), and a collapsed "Advanced" section for LineSize/TooLargeText/MemorySize/ThreadSize (blank = kue's default). Future search conditions grow this tab rather than the main form.
- **General** (app-wide `Config`, everything applies immediately, no Save button — checkboxes/radios save optimistically via `saveConfigPatch` and revert on failure): Always on top, Transparent mode, a Big/Middle/Small Size radio, and the Open command text input (saved on blur/Enter, with a Browse… file picker that quotes paths containing spaces).
- The compact input sizing is scoped to `.settings-window` (the base `.field` is sized for the main window's large search box).

### Window appearance

The main window is **always created with `BackgroundTypeTransparent`** (that option can't change at runtime); whether it *looks* transparent is decided entirely by CSS keyed on `data-transparent` (clearing the page background and overriding `--panel` with a translucent tint — every surface builds on `--panel`, so one variable flips the whole glass look), which is why the Transparent toggle needs no restart. An opaque CSS background makes it indistinguishable from a solid window. The settings window is always opaque. Note that CSS `backdrop-filter` cannot blur the desktop behind a transparent Wails window — readability comes from the tint's alpha alone (an Acrylic variant exists in history at commit 7901907 if OS-level blur is ever wanted).
