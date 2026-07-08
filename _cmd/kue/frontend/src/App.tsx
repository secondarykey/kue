import { useEffect, useRef, useState } from 'react'
import type { MouseEvent } from 'react'
import { Dialogs, Events, Window as WailsWindow } from '@wailsio/runtime'
import { FiSearch, FiSettings, FiX } from 'react-icons/fi'
import { SearchService } from '../bindings/kue-desktop/services'
import type { Result } from '../bindings/kue/models'
import type { ProgressEvent as SearchProgress } from '../bindings/kue-desktop/services/models'

// The window starts small enough to show just the search box (see main.go's
// initial Height), grows a bit to fit the Settings panel, and grows further
// once a search is running or has results.
const WINDOW_WIDTH = 1000
const COMPACT_WINDOW_HEIGHT = 100
const SETTINGS_WINDOW_HEIGHT = 240
const EXPANDED_WINDOW_HEIGHT = 760
const RESIZE_ANIMATION_MS = 220

function App() {
  const [directory, setDirectory] = useState('')
  const [words, setWords] = useState('')
  const [exclude, setExclude] = useState('')
  const [ignoreCase, setIgnoreCase] = useState(false)
  const [fileNameOnly, setFileNameOnly] = useState(false)
  const [recursive, setRecursive] = useState(true)
  const [results, setResults] = useState<Result[]>([])
  const [searching, setSearching] = useState(false)
  const [progress, setProgress] = useState<SearchProgress | null>(null)
  const [error, setError] = useState('')
  // Files are collapsed by default: a result set can contain far more lines
  // than can be rendered as DOM nodes without the UI hanging, so lines are
  // only rendered for files the user has expanded.
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  // Settings (Directory, Recursive, Exclude, case sensitivity, file-name-only)
  // are hidden by default so the common case stays a one-line search box.
  const [settingsOpen, setSettingsOpen] = useState(false)
  // The window is frameless (see main.go), so there's no native title bar to
  // minimise/close from; right-clicking anywhere brings up a small menu that
  // does it instead.
  const [windowMenu, setWindowMenu] = useState<{ x: number; y: number } | null>(null)

  // Results/progress arrive as events, not as the Search() return value (a
  // search over a big tree can find far more than fits comfortably in one
  // RPC response), so subscribe once for the lifetime of the app.
  const searchingRef = useRef(searching)
  searchingRef.current = searching
  const wordsInputRef = useRef<HTMLInputElement>(null)

  // Focus the search box on startup so the user can start typing immediately.
  useEffect(() => {
    wordsInputRef.current?.focus()
  }, [])

  useEffect(() => {
    const offResult = Events.On('search:result', (ev) => {
      const r = ev.data
      if (r) {
        setResults((prev) => [...prev, r])
      }
    })
    const offProgress = Events.On('search:progress', (ev) => {
      setProgress(ev.data)
    })
    const offDone = Events.On('search:done', () => {
      setSearching(false)
    })
    return () => {
      offResult()
      offProgress()
      offDone()
    }
  }, [])

  // Prefill Directory/Exclude from what was saved after the last successful
  // search (see SearchService.LastSearch / SearchService.Search).
  useEffect(() => {
    SearchService.LastSearch().then((last) => {
      if (last.directory) {
        setDirectory(last.directory)
      }
      if (last.exclude) {
        setExclude(last.exclude)
      }
    }).catch(console.error)
  }, [])

  const hasSearchActivity = searching || results.length > 0
  const targetWindowHeight = hasSearchActivity
    ? EXPANDED_WINDOW_HEIGHT
    : settingsOpen
      ? SETTINGS_WINDOW_HEIGHT
      : COMPACT_WINDOW_HEIGHT

  // Wails resizes the native window instantly, so the height change is
  // animated here in JS (repeated SetSize calls eased over ~220ms) to give
  // the window a smooth grow/shrink instead of a hard jump.
  const currentWindowHeightRef = useRef(COMPACT_WINDOW_HEIGHT)
  const resizeTokenRef = useRef(0)

  useEffect(() => {
    const token = ++resizeTokenRef.current
    const start = currentWindowHeightRef.current
    const target = targetWindowHeight
    if (start === target) {
      return
    }
    const startTime = performance.now()
    const step = (now: number) => {
      if (resizeTokenRef.current !== token) {
        return
      }
      const t = Math.min((now - startTime) / RESIZE_ANIMATION_MS, 1)
      const eased = 1 - Math.pow(1 - t, 3)
      const height = Math.round(start + (target - start) * eased)
      currentWindowHeightRef.current = height
      WailsWindow.SetSize(WINDOW_WIDTH, height).catch(console.error)
      if (t < 1) {
        requestAnimationFrame(step)
      }
    }
    requestAnimationFrame(step)
  }, [targetWindowHeight])

  useEffect(() => {
    if (!windowMenu) {
      return
    }
    const close = () => setWindowMenu(null)
    const closeOnEscape = (e: KeyboardEvent) => e.key === 'Escape' && close()
    window.addEventListener('click', close)
    window.addEventListener('resize', close)
    window.addEventListener('keydown', closeOnEscape)
    return () => {
      window.removeEventListener('click', close)
      window.removeEventListener('resize', close)
      window.removeEventListener('keydown', closeOnEscape)
    }
  }, [windowMenu])

  const openWindowMenu = (e: MouseEvent) => {
    e.preventDefault()
    setWindowMenu({ x: e.clientX, y: e.clientY })
  }

  const pickDirectory = async () => {
    const dir = await Dialogs.OpenFile({
      Title: 'Select a directory to search',
      CanChooseDirectories: true,
      CanChooseFiles: false,
    })
    if (dir) {
      setDirectory(dir as string)
    }
  }

  const toggleExpanded = (key: string) => {
    setExpanded((prev) => {
      const next = new Set(prev)
      if (next.has(key)) {
        next.delete(key)
      } else {
        next.add(key)
      }
      return next
    })
  }

  const runSearch = async () => {
    if (!directory || !words.trim() || searching) {
      return
    }
    setResults([])
    setProgress(null)
    setError('')
    setExpanded(new Set())
    setSearching(true)
    try {
      await SearchService.Search({
        Directory: directory,
        Words: words,
        Recursive: recursive,
        Exclude: exclude,
        IgnoreCase: ignoreCase,
        FileNameOnly: fileNameOnly,
      })
    } catch (err) {
      setError(String(err))
      setSearching(false)
    }
  }

  const cancelSearch = () => {
    SearchService.Cancel().catch(console.error)
  }

  const clearWords = () => {
    if (searching) {
      cancelSearch()
    }
    setWords('')
    setResults([])
    setProgress(null)
    setError('')
    setExpanded(new Set())
    wordsInputRef.current?.focus()
  }

  const totalMatches = results.reduce((sum, r) => sum + (r.lines?.length ?? 0), 0)

  return (
    <main className="app" onContextMenu={openWindowMenu}>
      <div className="search-form">
        <div className="field-row">
          <div className="input-group input-group--icon">
            <input
              ref={wordsInputRef}
              className="field"
              type="text"
              value={words}
              onChange={(e) => setWords(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && runSearch()}
              placeholder="Words to find (space separated)"
            />
            <div className="field-btn-group">
              {words && (
                <button className="field-btn field-btn-icon-sm" onClick={clearWords} aria-label="Clear" title="Clear">
                  <FiX />
                </button>
              )}
              {searching ? (
                <button className="field-btn field-btn-icon" onClick={cancelSearch} aria-label="Cancel" title="Cancel">
                  <FiX />
                </button>
              ) : (
                <button
                  className="field-btn field-btn-icon"
                  onClick={runSearch}
                  disabled={!directory || !words.trim()}
                  aria-label="Search"
                  title="Search"
                >
                  <FiSearch />
                </button>
              )}
            </div>
          </div>
          <button
            type="button"
            className={`icon-btn${settingsOpen ? ' is-active' : ''}`}
            onClick={() => setSettingsOpen((o) => !o)}
            aria-expanded={settingsOpen}
            aria-label="Settings"
            title="Settings"
          >
            <FiSettings />
          </button>
        </div>

        {settingsOpen && (
          <div className="settings-panel">
            <div className="field-row">
              <div className="input-group">
                <input
                  className="field"
                  type="text"
                  value={directory}
                  placeholder="Directory to search"
                  readOnly
                />
                <div className="field-btn-group">
                  <button className="field-btn" onClick={pickDirectory}>Browse…</button>
                </div>
              </div>
            </div>
            <div className="field-row">
              <input
                className="field"
                type="text"
                value={exclude}
                onChange={(e) => setExclude(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && runSearch()}
                placeholder="Exclude (space separated globs, e.g. node_modules .git *.zip pkg/mod)"
              />
            </div>
            <div className="field-row">
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={recursive}
                  onChange={(e) => setRecursive(e.target.checked)}
                />
                Recursive
              </label>
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={ignoreCase}
                  onChange={(e) => setIgnoreCase(e.target.checked)}
                />
                Ignore case
              </label>
              <label className="checkbox">
                <input
                  type="checkbox"
                  checked={fileNameOnly}
                  onChange={(e) => setFileNameOnly(e.target.checked)}
                />
                Search file names only
              </label>
            </div>
          </div>
        )}
      </div>

      {error && <p className="error">{error}</p>}

      {(searching || results.length > 0) && (
        <div className="results">
          <p className="results-summary">
            {searching && <span className="results-status">Searching… </span>}
            <span className="results-fraction">{results.length}/{progress?.filesScanned ?? 0}</span> files
            {totalMatches > 0 && (
              <span className="results-extra"> ({totalMatches} line{totalMatches === 1 ? '' : 's'})</span>
            )}
          </p>
          {results.map((r) => {
            const key = r.root + '/' + r.path
            const isOpen = expanded.has(key)
            const lineCount = r.lines?.length ?? 0
            return (
              <div className="result" key={key}>
                <button className="result-header" onClick={() => toggleExpanded(key)}>
                  <span className="result-caret">{isOpen ? '▾' : '▸'}</span>
                  <span className="result-path">{r.relativePath}</span>
                  {r.binary && <span className="badge">binary</span>}
                  <span className="result-count">{lineCount}</span>
                </button>
                {isOpen && r.lines?.map((line, i) => line && (
                  <div className="result-line" key={i}>
                    <span className="line-pos">{line.row}:{line.col}</span>
                    <span className="line-text">{line.line}</span>
                  </div>
                ))}
              </div>
            )
          })}
        </div>
      )}

      {windowMenu && (
        <div
          className="window-menu"
          style={{ left: windowMenu.x, top: windowMenu.y }}
          onClick={(e) => e.stopPropagation()}
        >
          <button className="window-menu-item" onClick={() => { setWindowMenu(null); WailsWindow.OpenDevTools() }}>
            Open DevTools
          </button>
          <button className="window-menu-item" onClick={() => { setWindowMenu(null); WailsWindow.Minimise() }}>
            Minimize
          </button>
          <button className="window-menu-item" onClick={() => { setWindowMenu(null); WailsWindow.Close() }}>
            Close
          </button>
        </div>
      )}
    </main>
  )
}

export default App
