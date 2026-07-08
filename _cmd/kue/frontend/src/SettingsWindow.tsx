import { useEffect, useState } from 'react'
import { Dialogs, Events, Window as WailsWindow } from '@wailsio/runtime'
import { FiX } from 'react-icons/fi'
import { SettingsService } from '../bindings/kue-desktop/services'
import type { Preset } from '../bindings/kue-desktop/internal/settings/models'

function emptyPreset(): Preset {
  return {
    name: '',
    directory: '',
    exclude: '',
    recursive: true,
    ignoreCase: false,
    fileNameOnly: false,
  }
}

// SettingsWindow is the content of the separate 640x480 window opened by
// SettingsService.OpenWindow() (see App.tsx's ?window=settings routing). It
// lists saved presets and lets the user create, edit, rename, and delete
// them.
function SettingsWindow() {
  const [presets, setPresets] = useState<Preset[]>([])
  // Name of the preset currently loaded into the form, or null while
  // composing a brand-new (not yet saved) preset. Kept separate from
  // form.name so a rename is tracked correctly (see SavePreset's
  // originalName parameter).
  const [originalName, setOriginalName] = useState<string | null>(null)
  const [form, setForm] = useState<Preset>(emptyPreset())
  const [formError, setFormError] = useState('')

  const loadPreset = (p: Preset | null) => {
    setFormError('')
    if (p) {
      setOriginalName(p.name)
      setForm({ ...p })
    } else {
      setOriginalName(null)
      setForm(emptyPreset())
    }
  }

  // Load presets on startup and preselect the one used last (or the first
  // preset, or a blank "New" form if there are none yet).
  useEffect(() => {
    SettingsService.Store().then((store) => {
      const next = store.presets ?? []
      setPresets(next)
      loadPreset(next.find((p) => p.name === store.lastUsed) ?? next[0] ?? null)
    }).catch(console.error)
  }, [])

  // Other windows (or this one, after Save/Delete) can change the preset
  // list; keep it in sync.
  useEffect(() => {
    const off = Events.On('settings:changed', (ev) => {
      setPresets(ev.data.presets ?? [])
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

  const pickDirectory = async () => {
    const dir = await Dialogs.OpenFile({
      Title: 'Select a directory to search',
      CanChooseDirectories: true,
      CanChooseFiles: false,
    })
    if (dir) {
      setForm((f) => ({ ...f, directory: dir as string }))
    }
  }

  const handleSave = async () => {
    const name = form.name.trim()
    if (!name) {
      setFormError('Name is required')
      return
    }
    if (!form.directory) {
      setFormError('Directory is required')
      return
    }
    setFormError('')
    try {
      await SettingsService.SavePreset(originalName ?? '', { ...form, name })
      setOriginalName(name)
      setForm((f) => ({ ...f, name }))
    } catch (err) {
      setFormError(String(err))
    }
  }

  const handleDelete = async () => {
    if (originalName === null) {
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
        <span className="settings-title">Presets</span>
        <button
          className="settings-close-btn"
          onClick={() => WailsWindow.Close()}
          aria-label="Close"
          title="Close"
        >
          <FiX />
        </button>
      </div>

      <div className="settings-body">
        <div className="settings-list">
          <button type="button" className="settings-new-btn" onClick={() => loadPreset(null)}>+ New</button>
          <div className="settings-list-items">
            {presets.map((p) => (
              <button
                type="button"
                key={p.name}
                className={`settings-list-item${originalName === p.name ? ' is-selected' : ''}`}
                onClick={() => loadPreset(p)}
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

          <label className="settings-label">
            Directory
            <div className="input-group">
              <input
                className="field"
                type="text"
                value={form.directory}
                placeholder="Directory to search"
                readOnly
              />
              <div className="field-btn-group">
                <button type="button" className="field-btn" onClick={pickDirectory}>Browse…</button>
              </div>
            </div>
          </label>

          <label className="settings-label">
            Exclude
            <input
              className="field"
              type="text"
              value={form.exclude}
              onChange={(e) => setForm((f) => ({ ...f, exclude: e.target.value }))}
              placeholder="Exclude (space separated globs, e.g. node_modules .git *.zip pkg/mod)"
            />
          </label>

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

          {formError && <p className="error">{formError}</p>}

          <div className="settings-actions">
            <button type="button" className="field-btn settings-save-btn" onClick={handleSave}>Save</button>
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
