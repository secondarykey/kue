import { useEffect, useRef, useState } from 'react'
import type { KeyboardEvent } from 'react'
import { Dialogs, Events, Window as WailsWindow } from '@wailsio/runtime'
import { FiCheck, FiX } from 'react-icons/fi'
import { AppService, SettingsService } from '../bindings/kue-desktop/services'
import type { Config, Preset } from '../bindings/kue-desktop/internal/settings/models'

const defaultConfig: Config = { alwaysOnTop: true, openCommand: '', transparent: true, windowSize: 'big' }

// Tooltip for the Include/Exclude inputs. kue matches these globs with Go's
// path.Match against paths relative to each directory, where "/" is the
// separator and "\" is an escape — unlike the Windows paths shown in the
// Directories list, so a Windows user's natural "a\b" silently never matches.
const GLOB_TOOLTIP =
  'Glob pattern, relative to each directory. Use "/" as the separator ("\\" is not a separator), no drive letter. ' +
  'Matches a name or a path suffix at any depth, e.g. node_modules, *.zip, pkg/mod'

// Main-window size modes (Config.WindowSize); '' is treated as 'big'.
const WINDOW_SIZE_MODES = ['big', 'middle', 'small'] as const

function emptyPreset(): Preset {
  return {
    name: '',
    directories: [],
    include: [],
    exclude: [],
    recursive: true,
    ignoreCase: false,
    fileNameOnly: false,
    and: false,
    scopeFile: false,
    firstMatchOnly: false,
    binary: false,
    lineSize: 0,
    tooLargeText: '',
    memorySize: 0,
    threadSize: 0,
  }
}

// presetKey serializes a preset for "has the form changed since it was
// loaded/saved?" checks: nil lists count as empty, the name is compared
// trimmed (Save trims it), and keys are sorted so field order (emptyPreset
// vs. a preset decoded from Go) doesn't matter.
function presetKey(p: Preset): string {
  const normalized = {
    ...p,
    name: p.name.trim(),
    directories: p.directories ?? [],
    include: p.include ?? [],
    exclude: p.exclude ?? [],
  }
  return JSON.stringify(normalized, Object.keys(normalized).sort())
}

// A small reusable "list of strings" editor: shows the currently registered
// entries as removable rows, plus a text input + Add button (also
// triggerable via Enter) to append a new one. Used for both Include and
// Exclude glob-pattern lists.
function ListEditor({
  values,
  onChange,
  placeholder,
  title,
}: {
  values: string[]
  onChange: (next: string[]) => void
  placeholder: string
  // Tooltip for the input (the UI has no inline help text).
  title?: string
}) {
  const [draft, setDraft] = useState('')

  const add = () => {
    const v = draft.trim()
    if (!v || values.includes(v)) {
      setDraft('')
      return
    }
    onChange([...values, v])
    setDraft('')
  }

  const remove = (v: string) => {
    onChange(values.filter((x) => x !== v))
  }

  const handleKeyDown = (e: KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      add()
    }
  }

  return (
    <div className="list-editor">
      {values.length > 0 && (
        <div className="list-editor-rows">
          {values.map((v) => (
            <div className="list-editor-row" key={v}>
              <span className="list-editor-value">{v}</span>
              <button
                type="button"
                className="list-editor-remove"
                onClick={() => remove(v)}
                aria-label={`Remove ${v}`}
                title="Remove"
              >
                <FiX />
              </button>
            </div>
          ))}
        </div>
      )}
      <div className="input-group">
        <input
          className="field"
          type="text"
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          onKeyDown={handleKeyDown}
          placeholder={placeholder}
          title={title}
        />
        <div className="field-btn-group">
          <button type="button" className="field-btn" onClick={add}>Add</button>
        </div>
      </div>
    </div>
  )
}

// SettingsWindow is the content of the separate 640x560 window opened by
// SettingsService.OpenWindow() (see App.tsx's ?window=settings routing). It
// lists saved presets and lets the user create, edit, rename, and delete
// them.
function SettingsWindow() {
  const [tab, setTab] = useState<'presets' | 'general'>('presets')

  const [presets, setPresets] = useState<Preset[]>([])
  // Name of the preset currently loaded into the form, or null while
  // composing a brand-new (not yet saved) preset. Kept separate from
  // form.name so a rename is tracked correctly (see SavePreset's
  // originalName parameter).
  const [originalName, setOriginalName] = useState<string | null>(null)
  const [form, setForm] = useState<Preset>(emptyPreset())
  // The form as last loaded or saved; the form is dirty while it differs.
  const [savedForm, setSavedForm] = useState<Preset>(emptyPreset())
  const dirty = presetKey(form) !== presetKey(savedForm)
  const [formError, setFormError] = useState('')
  // Briefly true after a successful Save, so the button can confirm it.
  const [justSaved, setJustSaved] = useState(false)
  const justSavedTimerRef = useRef<number | undefined>(undefined)
  useEffect(() => () => window.clearTimeout(justSavedTimerRef.current), [])

  const [config, setConfig] = useState<Config>(defaultConfig)
  const [configError, setConfigError] = useState('')
  // Open command is edited as free text and only saved on blur/Enter (not on
  // every keystroke); kept as separate draft state so it can diverge from
  // config.openCommand while being typed.
  const [openCommandDraft, setOpenCommandDraft] = useState('')

  // The running app's version (embedded from _cmd/kue/version), shown on
  // the General tab.
  const [appVersion, setAppVersion] = useState('')
  useEffect(() => {
    AppService.Version().then(setAppVersion).catch(console.error)
  }, [])

  const loadPreset = (p: Preset | null) => {
    setFormError('')
    setJustSaved(false)
    const next = p
      ? { ...p, directories: p.directories ?? [], include: p.include ?? [], exclude: p.exclude ?? [] }
      : emptyPreset()
    setOriginalName(p ? p.name : null)
    setForm(next)
    setSavedForm(next)
  }

  // Load presets on startup and preselect the one used last (or the first
  // preset, or a blank "New" form if there are none yet).
  useEffect(() => {
    SettingsService.Store().then((store) => {
      const next = store.presets ?? []
      setPresets(next)
      loadPreset(next.find((p) => p.name === store.lastUsed) ?? next[0] ?? null)
      const loadedConfig = store.config ?? defaultConfig
      setConfig(loadedConfig)
      setOpenCommandDraft(loadedConfig.openCommand ?? '')
    }).catch(console.error)
  }, [])

  // Other windows (or this one, after Save/Delete/SaveConfig) can change the
  // preset list or Config; keep both in sync. Editing conflicts (this
  // window's draft vs. a concurrent edit elsewhere) aren't a concern here.
  useEffect(() => {
    const off = Events.On('settings:changed', (ev) => {
      setPresets(ev.data.presets ?? [])
      const nextConfig = ev.data.config ?? defaultConfig
      setConfig(nextConfig)
      setOpenCommandDraft(nextConfig.openCommand ?? '')
    })
    return off
  }, [])

  // If the preset currently loaded into the form was deleted elsewhere (a
  // second Settings window, for instance), fall back to the first remaining
  // preset.
  useEffect(() => {
    if (originalName !== null && !presets.some((p) => p.name === originalName)) {
      loadPreset(presets[0] ?? null)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [presets])

  const addDirectory = async () => {
    const dir = await Dialogs.OpenFile({
      Title: 'Select a directory to search',
      CanChooseDirectories: true,
      CanChooseFiles: false,
    })
    if (dir && typeof dir === 'string') {
      setForm((f) => {
        const dirs = f.directories ?? []
        if (dirs.includes(dir)) {
          return f
        }
        return { ...f, directories: [...dirs, dir] }
      })
    }
  }

  const removeDirectory = (dir: string) => {
    setForm((f) => ({ ...f, directories: (f.directories ?? []).filter((d) => d !== dir) }))
  }

  // Number inputs map an empty field to 0 (kue's "use the default" value)
  // and a 0 value back to an empty field; negative input is clamped to 0.
  const parseNonNegativeInt = (raw: string): number => {
    if (raw.trim() === '') {
      return 0
    }
    const n = parseInt(raw, 10)
    if (!Number.isFinite(n) || n < 0) {
      return 0
    }
    return n
  }

  // Returns whether the preset was saved, so the unsaved-changes prompt can
  // go on (or stay put) accordingly.
  const handleSave = async (): Promise<boolean> => {
    const name = form.name.trim()
    if (!name) {
      setFormError('Name is required')
      return false
    }
    if (!form.directories?.length) {
      setFormError('At least one directory is required')
      return false
    }
    setFormError('')
    const saved = { ...form, name }
    try {
      await SettingsService.SavePreset(originalName ?? '', saved)
      setOriginalName(name)
      setForm(saved)
      setSavedForm(saved)
      setJustSaved(true)
      window.clearTimeout(justSavedTimerRef.current)
      justSavedTimerRef.current = window.setTimeout(() => setJustSaved(false), 1500)
      return true
    } catch (err) {
      setFormError(String(err))
      return false
    }
  }

  // Asks what to do with unsaved preset edits before an in-app action would
  // drop them (closing, or loading another preset). Resolves true if the
  // action may go ahead. Deliberately not hooked to the window's
  // WindowClosing event: cancelling that would also block OS shutdown, so
  // Alt+F4 / taskbar close still close without asking.
  const confirmUnsaved = async (): Promise<boolean> => {
    if (!dirty) {
      return true
    }
    const label = form.name.trim() || originalName || '新しいプリセット'
    const answer = await Dialogs.Question({
      Title: 'Unsaved Changes',
      Message: `"${label}" の変更が保存されていません。保存しますか？`,
      Buttons: [
        { Label: 'Save', IsDefault: true },
        { Label: 'Discard' },
        { Label: 'Cancel', IsCancel: true },
      ],
    })
    if (answer === 'Save') {
      return handleSave()
    }
    return answer === 'Discard'
  }

  const selectPreset = async (p: Preset | null) => {
    if (await confirmUnsaved()) {
      loadPreset(p)
    }
  }

  const handleClose = async () => {
    if (await confirmUnsaved()) {
      WailsWindow.Close()
    }
  }

  // Applied optimistically (no Save button for General settings) — reverted
  // if SaveConfig fails. Shared by the Window checkboxes.
  const saveConfigPatch = async (patch: Partial<Config>) => {
    const previous = config
    const next = { ...config, ...patch }
    setConfigError('')
    setConfig(next)
    try {
      await SettingsService.SaveConfig(next)
    } catch (err) {
      setConfig(previous)
      setConfigError(String(err))
    }
  }

  // Saved on blur/Enter (or straight from the Browse picker) rather than
  // per-keystroke; a no-op if the trimmed value hasn't actually changed.
  // Reverts the draft to the last-saved value if SaveConfig fails.
  const saveOpenCommand = async (raw: string) => {
    const value = raw.trim()
    setOpenCommandDraft(value)
    if (value === config.openCommand) {
      return
    }
    setConfigError('')
    const previous = config
    setConfig({ ...config, openCommand: value })
    try {
      await SettingsService.SaveConfig({ ...config, openCommand: value })
    } catch (err) {
      setConfig(previous)
      setOpenCommandDraft(previous.openCommand)
      setConfigError(String(err))
    }
  }

  const commitOpenCommand = () => saveOpenCommand(openCommandDraft)

  // Pick the program with a file dialog; the path lands quoted (when it
  // contains spaces) so internal/opener's splitCommand keeps it whole, and
  // extra arguments can still be typed after it by hand.
  const browseOpenCommand = async () => {
    const file = await Dialogs.OpenFile({
      Title: 'Select the program used to open files',
      CanChooseDirectories: false,
      CanChooseFiles: true,
    })
    if (file && typeof file === 'string') {
      await saveOpenCommand(file.includes(' ') ? `"${file}"` : file)
    }
  }

  const handleDelete = async () => {
    if (originalName === null) {
      return
    }
    const answer = await Dialogs.Question({
      Title: 'Delete Preset',
      Message: `"${originalName}" を削除しますか？`,
      Buttons: [
        { Label: 'Delete', IsDefault: true },
        { Label: 'Cancel', IsCancel: true },
      ],
    })
    if (answer !== 'Delete') {
      return
    }
    setFormError('')
    try {
      await SettingsService.DeletePreset(originalName)
    } catch (err) {
      setFormError(String(err))
    }
  }

  return (
    <div className="settings-window">
      <div className="settings-titlebar">
        <div className="settings-tabs">
          <button
            type="button"
            className={`settings-tab${tab === 'presets' ? ' is-active' : ''}`}
            onClick={() => setTab('presets')}
          >
            Presets
          </button>
          <button
            type="button"
            className={`settings-tab${tab === 'general' ? ' is-active' : ''}`}
            onClick={() => setTab('general')}
          >
            General
          </button>
        </div>
        <button
          className="settings-close-btn"
          onClick={handleClose}
          aria-label="Close"
          title="Close"
        >
          <FiX />
        </button>
      </div>

      {tab === 'general' && (
        <div className="settings-general">
          <div className="settings-section">
            <span className="settings-section-title">Window</span>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={config.alwaysOnTop}
                onChange={(e) => saveConfigPatch({ alwaysOnTop: e.target.checked })}
              />
              Always on top
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={config.transparent}
                onChange={(e) => saveConfigPatch({ transparent: e.target.checked })}
              />
              Transparent mode
            </label>
            <p className="settings-hint">
              Glass look for the main window: the window background and control surfaces let the desktop show
              through. Applies immediately.
            </p>
          </div>
          <div className="settings-section">
            <span className="settings-section-title">Size</span>
            <div className="settings-radio-group">
              {WINDOW_SIZE_MODES.map((s) => (
                <label className="checkbox" key={s}>
                  <input
                    type="radio"
                    name="windowSize"
                    checked={(config.windowSize === 'middle' || config.windowSize === 'small' ? config.windowSize : 'big') === s}
                    onChange={() => saveConfigPatch({ windowSize: s })}
                  />
                  {s.charAt(0).toUpperCase() + s.slice(1)}
                </label>
              ))}
            </div>
            <p className="settings-hint">
              Scales the main window and its search controls; the results text stays the same size. Applies
              immediately.
            </p>
          </div>
          <div className="settings-section">
            <span className="settings-section-title">Files</span>
            <label className="settings-label">
              Open command
              <div className="input-group">
                <input
                  className="field"
                  type="text"
                  value={openCommandDraft}
                  onChange={(e) => setOpenCommandDraft(e.target.value)}
                  onBlur={commitOpenCommand}
                  onKeyDown={(e) => e.key === 'Enter' && (e.currentTarget as HTMLInputElement).blur()}
                  placeholder="explorer / open / xdg-open (OS default)"
                />
                <div className="field-btn-group">
                  <button type="button" className="field-btn" onClick={browseOpenCommand}>Browse…</button>
                </div>
              </div>
            </label>
            <p className="settings-hint">
              Blank = OS default. Quote a program path containing spaces. The file's full path is appended as the
              last argument.
            </p>
          </div>
          {configError && <p className="error">{configError}</p>}
          <div className="settings-section settings-about">
            <span className="settings-section-title">About</span>
            <span className="settings-version">Kue {appVersion && `v${appVersion}`}</span>
          </div>
        </div>
      )}

      <div className={`settings-body${tab === 'presets' ? '' : ' is-hidden'}`}>
        <div className="settings-list">
          <button type="button" className="settings-new-btn" onClick={() => selectPreset(null)}>+ New</button>
          <div className="settings-list-items">
            {presets.map((p) => (
              <button
                type="button"
                key={p.name}
                className={`settings-list-item${originalName === p.name ? ' is-selected' : ''}`}
                onClick={() => selectPreset(p)}
              >
                {p.name}
              </button>
            ))}
            {presets.length === 0 && <p className="settings-empty-hint">No presets yet.</p>}
          </div>
        </div>

        <div className="settings-form">
          <label className="settings-label">
            Name
            <input
              className="field"
              type="text"
              value={form.name}
              onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))}
              placeholder="Preset name"
            />
          </label>

          <div className="settings-section">
            <span className="settings-section-title">Directories</span>
            {(form.directories?.length ?? 0) > 0 && (
              <div className="list-editor-rows">
                {form.directories!.map((d) => (
                  <div className="list-editor-row" key={d}>
                    <span className="list-editor-value">{d}</span>
                    <button
                      type="button"
                      className="list-editor-remove"
                      onClick={() => removeDirectory(d)}
                      aria-label={`Remove ${d}`}
                      title="Remove"
                    >
                      <FiX />
                    </button>
                  </div>
                ))}
              </div>
            )}
            <button type="button" className="field-btn settings-add-btn" onClick={addDirectory}>Add directory…</button>
          </div>

          <div className="field-row">
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.recursive}
                onChange={(e) => setForm((f) => ({ ...f, recursive: e.target.checked }))}
              />
              Recursive
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.ignoreCase}
                onChange={(e) => setForm((f) => ({ ...f, ignoreCase: e.target.checked }))}
              />
              Ignore case
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.fileNameOnly}
                onChange={(e) => setForm((f) => ({ ...f, fileNameOnly: e.target.checked }))}
              />
              Search file names only
            </label>
          </div>

          <div className="settings-section">
            <span className="settings-section-title">Include</span>
            <p className="settings-hint">Only matching files are searched</p>
            <ListEditor
              values={form.include ?? []}
              onChange={(next) => setForm((f) => ({ ...f, include: next }))}
              placeholder="e.g. *.go or src/*.ts"
              title={GLOB_TOOLTIP}
            />
          </div>

          <div className="settings-section">
            <span className="settings-section-title">Exclude</span>
            <p className="settings-hint">Matching files and directories are skipped</p>
            <ListEditor
              values={form.exclude ?? []}
              onChange={(next) => setForm((f) => ({ ...f, exclude: next }))}
              placeholder="e.g. node_modules, *.zip, pkg/mod"
              title={GLOB_TOOLTIP}
            />
          </div>

          <div className="settings-section">
            <span className="settings-section-title">Match options</span>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.and}
                onChange={(e) => setForm((f) => ({ ...f, and: e.target.checked }))}
              />
              AND (all words must match)
            </label>
            <div className="settings-radio-group">
              <label className={`checkbox${!form.and ? ' is-disabled' : ''}`}>
                <input
                  type="radio"
                  name="scope"
                  disabled={!form.and}
                  checked={!form.scopeFile}
                  onChange={() => setForm((f) => ({ ...f, scopeFile: false }))}
                />
                Same line
              </label>
              <label className={`checkbox${!form.and ? ' is-disabled' : ''}`}>
                <input
                  type="radio"
                  name="scope"
                  disabled={!form.and}
                  checked={form.scopeFile}
                  onChange={() => setForm((f) => ({ ...f, scopeFile: true }))}
                />
                Same file
              </label>
            </div>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.firstMatchOnly}
                onChange={(e) => setForm((f) => ({ ...f, firstMatchOnly: e.target.checked }))}
              />
              Stop at first matching line
            </label>
            <label className="checkbox">
              <input
                type="checkbox"
                checked={form.binary}
                onChange={(e) => setForm((f) => ({ ...f, binary: e.target.checked }))}
              />
              Search binary files
            </label>
          </div>

          <details className="settings-advanced">
            <summary>Advanced</summary>
            <div className="settings-advanced-body">
              <label className="settings-label">
                Line size
                <input
                  className="field"
                  type="number"
                  min={0}
                  value={form.lineSize > 0 ? form.lineSize : ''}
                  onChange={(e) => setForm((f) => ({ ...f, lineSize: parseNonNegativeInt(e.target.value) }))}
                  placeholder="256"
                />
              </label>
              <label className="settings-label">
                Too-large suffix
                <input
                  className="field"
                  type="text"
                  value={form.tooLargeText}
                  onChange={(e) => setForm((f) => ({ ...f, tooLargeText: e.target.value }))}
                  placeholder="...(TooLarge)"
                />
              </label>
              <label className="settings-label">
                Buffer size
                <input
                  className="field"
                  type="number"
                  min={0}
                  value={form.memorySize > 0 ? form.memorySize : ''}
                  onChange={(e) => setForm((f) => ({ ...f, memorySize: parseNonNegativeInt(e.target.value) }))}
                  placeholder="65536"
                />
              </label>
              <label className="settings-label">
                Threads
                <input
                  className="field"
                  type="number"
                  min={0}
                  value={form.threadSize > 0 ? form.threadSize : ''}
                  onChange={(e) => setForm((f) => ({ ...f, threadSize: parseNonNegativeInt(e.target.value) }))}
                  placeholder="auto"
                />
              </label>
            </div>
          </details>

          {formError && <p className="error">{formError}</p>}

          <div className="settings-actions">
            <button
              type="button"
              className={`field-btn settings-save-btn${justSaved ? ' is-saved' : ''}`}
              onClick={handleSave}
              disabled={!dirty}
            >
              {justSaved ? <><FiCheck /> Saved</> : 'Save'}
            </button>
            {originalName !== null && (
              <button type="button" className="field-btn settings-delete-btn" onClick={handleDelete}>Delete</button>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}

export default SettingsWindow
