import { useEffect, useRef, useState } from 'react'
import type { MouseEvent } from 'react'
import { Clipboard, Events, Window as WailsWindow } from '@wailsio/runtime'
import { FiCheck, FiCopy, FiSearch, FiSettings, FiSquare, FiX } from 'react-icons/fi'
import { OpenService, SearchService, SettingsService } from '../bindings/kue-desktop/services'
import type { Result } from '../bindings/kue/models'
import type { ProgressEvent as SearchProgress } from '../bindings/kue-desktop/services/models'
import type { Config, Preset } from '../bindings/kue-desktop/internal/settings/models'

// The window starts small enough to show just the search box (see main.go's
// initial size) and grows once a search is running or has results.
//
// Per-size-mode dimensions (Config.WindowSize). compact hugs the search row
// at each scale: font * 1.2 line-height + 2 * vertical padding + 2px border,
// trimmed by a px or two of slack — the control scales live in style.css's
// size-mode CSS variables, and .app has no vertical padding (left-only).
// Keep in sync with main.go's initial-size switch.
type SizeMode = 'big' | 'middle' | 'small'
const WINDOW_SIZES: Record<SizeMode, { width: number; compact: number }> = {
  big: { width: 1000, compact: 62 },
  middle: { width: 760, compact: 45 },
  // 39 is the practical Windows minimum window height; small's control
  // paddings are sized to fill it exactly rather than fight it.
  small: { width: 560, compact: 39 },
}
// The results list is rendered at the same (smallest) text size in every
// mode, so the expanded height doesn't scale with it.
const EXPANDED_WINDOW_HEIGHT = 760
// Extra height for the collapsed-results state: the .app gap (0.5rem) plus
// the plain-text results-summary line (~16px), rounded up — the window is
// transparent, so a px of slack at the bottom is invisible.
const COLLAPSED_RESULTS_EXTRA = 26
// While the list is visible the user may resize the window vertically, but
// no further down than this much list below the summary line — fully hiding
// the list is the summary toggle's job, not the resize handle's.
const EXPANDED_MIN_LIST_HEIGHT = 60
// The width is user-resizable in every state; this just keeps the search
// row's overlaid controls from colliding.
const MIN_WINDOW_WIDTH = 320

// The three window states: no results at all, results folded behind the
// summary line, and the list visible. Only 'expanded' lets the user resize
// vertically; the other two pin the height.
type WindowState = 'compact' | 'collapsed' | 'expanded'
const RESIZE_ANIMATION_MS = 220
// How many result files are rendered at once; scrolling to the bottom of the
// list reveals the next page (see the IntersectionObserver effect below).
const RESULT_PAGE_SIZE = 100

// joinPath builds the full OS path a result came from, for display and for
// OpenService.OpenResult. root is always an absolute OS path (see kue's
// Directories(), which resolves each entry via filepath.Abs); relativePath
// is always "/"-separated (fs.FS-style). If root looks like a Windows path
// (contains a backslash), the join uses "\" so the displayed path matches
// what Explorer would show; otherwise it uses "/".
function joinPath(root: string, relativePath: string): string {
  const sep = root.includes('\\') ? '\\' : '/'
  const rel = sep === '\\' ? relativePath.replace(/\//g, '\\') : relativePath
  const base = root.endsWith(sep) ? root.slice(0, -1) : root
  return rel ? `${base}${sep}${rel}` : base
}

function normalizeSizeMode(cfg: Config | null | undefined): SizeMode {
  const s = cfg?.windowSize
  return s === 'middle' || s === 'small' ? s : 'big'
}

// Reflects the Config's appearance settings onto <html>, which is what
// style.css keys the transparent-glass look and the size-mode control
// scales on (see App.tsx, which seeds the attributes before the Config has
// loaded). Returns the size mode so the caller can also resize the window.
function applyWindowConfig(cfg: Config | null | undefined): SizeMode {
  document.documentElement.dataset.transparent = String(cfg?.transparent ?? true)
  const size = normalizeSizeMode(cfg)
  document.documentElement.dataset.size = size
  return size
}

function MainWindow() {
  const [words, setWords] = useState('')
  const [results, setResults] = useState<Result[]>([])
  const [searching, setSearching] = useState(false)
  const [progress, setProgress] = useState<SearchProgress | null>(null)
  const [error, setError] = useState('')
  // Files are collapsed by default: a result set can contain far more lines
  // than can be rendered as DOM nodes without the UI hanging, so lines are
  // only rendered for files the user has expanded.
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  // All results stay in memory, but only the first visibleCount file headers
  // are rendered: a search can match tens of thousands of files, and mounting
  // a header per file would both bloat the DOM and make the per-result
  // re-render during a running search grow with the result count.
  const [visibleCount, setVisibleCount] = useState(RESULT_PAGE_SIZE)
  // Search settings (Directory, Recursive, Exclude, case sensitivity,
  // file-name-only) now live in named presets, edited in the separate
  // Settings window (see SettingsWindow.tsx); this window only picks one.
  const [presets, setPresets] = useState<Preset[]>([])
  const [selectedName, setSelectedName] = useState('')
  // Config.WindowSize; drives the window dimensions below (the control
  // scales are pure CSS, keyed on the data-size attribute applyWindowConfig
  // stamps).
  const [sizeMode, setSizeMode] = useState<SizeMode>('big')
  // Folds the result list away (clicking the summary bar toggles it) while
  // the summary itself — and its live counters — stay visible; the window
  // shrinks to just the search row + summary bar.
  const [resultsCollapsed, setResultsCollapsed] = useState(false)
  // Whether a search has been run since the words were last cleared: keeps
  // the summary line visible after a search that found nothing, instead of
  // the whole results UI vanishing as if nothing had happened.
  const [hasSearched, setHasSearched] = useState(false)

  // Results/progress arrive as events, not as the Search() return value (a
  // search over a big tree can find far more than fits comfortably in one
  // RPC response), so subscribe once for the lifetime of the app.
  const searchingRef = useRef(searching)
  searchingRef.current = searching
  const wordsInputRef = useRef<HTMLInputElement>(null)
  const resultsRef = useRef<HTMLDivElement>(null)
  const sentinelRef = useRef<HTMLDivElement>(null)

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
    const offSettings = Events.On('settings:changed', (ev) => {
      const store = ev.data
      const next = store.presets ?? []
      setPresets(next)
      setSelectedName((prev) => (next.some((p) => p.name === prev) ? prev : (next[0]?.name ?? '')))
      setSizeMode(applyWindowConfig(store.config))
    })
    return () => {
      offResult()
      offProgress()
      offDone()
      offSettings()
    }
  }, [])

  // Load presets on startup and preselect the one used last time (falling
  // back to the first preset if there is one).
  useEffect(() => {
    SettingsService.Store().then((store) => {
      const next = store.presets ?? []
      setPresets(next)
      setSelectedName(next.some((p) => p.name === store.lastUsed) ? store.lastUsed : (next[0]?.name ?? ''))
      setSizeMode(applyWindowConfig(store.config))
    }).catch(console.error)
  }, [])

  const hasSearchActivity = searching || hasSearched || results.length > 0
  const windowState: WindowState = !hasSearchActivity ? 'compact' : resultsCollapsed ? 'collapsed' : 'expanded'

  // A search that ends with no matches folds down to just the summary line
  // ("0/N files") rather than leaving a big empty panel open.
  useEffect(() => {
    if (!searching && hasSearched && results.length === 0) {
      setResultsCollapsed(true)
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [searching])

  // Wails resizes the native window instantly, so size changes are animated
  // here in JS (repeated SetSize calls eased over ~220ms) to give the window
  // a smooth grow/shrink instead of a hard jump. Seeded from the window's
  // actual size — main.go already created it at the persisted size mode, so
  // animating from a hardcoded guess would visibly bounce on startup for
  // non-"big" modes.
  const currentWindowSizeRef = useRef({ width: window.innerWidth, height: window.innerHeight })
  const resizeTokenRef = useRef(0)
  const animatingRef = useRef(false)
  // Manual (OS edge-drag) resizes the user made: the width survives every
  // state change (reset only when the size mode changes), and the height
  // picked while the list was visible is reused for the next expand.
  const userWidthRef = useRef(window.innerWidth)
  const expandedHeightRef = useRef(EXPANDED_WINDOW_HEIGHT)
  const windowStateRef = useRef(windowState)
  windowStateRef.current = windowState

  // Record manual resizes; while the animation below runs, resize events
  // are our own SetSize calls, not the user's, so they're skipped.
  useEffect(() => {
    const onResize = () => {
      if (animatingRef.current) {
        return
      }
      currentWindowSizeRef.current = { width: window.innerWidth, height: window.innerHeight }
      userWidthRef.current = window.innerWidth
      if (windowStateRef.current === 'expanded') {
        expandedHeightRef.current = window.innerHeight
      }
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])

  const prevSizeModeRef = useRef<SizeMode | null>(null)

  useEffect(() => {
    // A size-mode change resets the width to the mode's default; any other
    // state change keeps the width the user dragged the window to.
    if (prevSizeModeRef.current !== sizeMode) {
      prevSizeModeRef.current = sizeMode
      userWidthRef.current = WINDOW_SIZES[sizeMode].width
    }
    const compactHeight = WINDOW_SIZES[sizeMode].compact
    const collapsedHeight = compactHeight + COLLAPSED_RESULTS_EXTRA
    const minExpandedHeight = collapsedHeight + EXPANDED_MIN_LIST_HEIGHT
    const targetWidth = userWidthRef.current
    const targetHeight =
      windowState === 'compact' ? compactHeight :
      windowState === 'collapsed' ? collapsedHeight :
      Math.max(expandedHeightRef.current, minExpandedHeight)

    // OS-resize constraints per state (a 0 axis means unconstrained):
    // height is pinned to the state's fixed value except while the list is
    // visible, where the user may resize it down to a sliver of list;
    // width is only ever bounded by the minimum.
    const applyConstraints = () => {
      if (windowState === 'expanded') {
        WailsWindow.SetMinSize(MIN_WINDOW_WIDTH, minExpandedHeight).catch(console.error)
        WailsWindow.SetMaxSize(0, 0).catch(console.error)
      } else {
        WailsWindow.SetMinSize(MIN_WINDOW_WIDTH, targetHeight).catch(console.error)
        WailsWindow.SetMaxSize(0, targetHeight).catch(console.error)
      }
    }

    const token = ++resizeTokenRef.current
    animatingRef.current = false
    const start = { ...currentWindowSizeRef.current }
    if (start.width === targetWidth && start.height === targetHeight) {
      applyConstraints()
      return
    }

    // Loosen the previous state's height pin so the animation can pass
    // through intermediate sizes; the new constraints land with the target.
    WailsWindow.SetMinSize(MIN_WINDOW_WIDTH, 0).catch(console.error)
    WailsWindow.SetMaxSize(0, 0).catch(console.error)
    animatingRef.current = true
    const startTime = performance.now()
    const step = (now: number) => {
      if (resizeTokenRef.current !== token) {
        return
      }
      const t = Math.min((now - startTime) / RESIZE_ANIMATION_MS, 1)
      const eased = 1 - Math.pow(1 - t, 3)
      const width = Math.round(start.width + (targetWidth - start.width) * eased)
      const height = Math.round(start.height + (targetHeight - start.height) * eased)
      currentWindowSizeRef.current = { width, height }
      WailsWindow.SetSize(width, height).catch(console.error)
      if (t < 1) {
        requestAnimationFrame(step)
      } else {
        animatingRef.current = false
        applyConstraints()
      }
    }
    requestAnimationFrame(step)
  }, [windowState, sizeMode])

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

  const hasMoreResults = results.length > visibleCount

  // Reveal the next page when the sentinel at the bottom of the list scrolls
  // into view. Recreated whenever visibleCount grows or the sentinel
  // (un)mounts so a sentinel that is still in view after a page is appended
  // immediately triggers the next page.
  useEffect(() => {
    const sentinel = sentinelRef.current
    if (!sentinel) {
      return
    }
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries.some((e) => e.isIntersecting)) {
          setVisibleCount((c) => c + RESULT_PAGE_SIZE)
        }
      },
      { root: resultsRef.current, rootMargin: '200px 0px' },
    )
    observer.observe(sentinel)
    return () => observer.disconnect()
  }, [hasMoreResults, visibleCount])

  const selectedPreset = presets.find((p) => p.name === selectedName) ?? null

  const selectPreset = (name: string) => {
    setSelectedName(name)
    SettingsService.SetLastUsed(name).catch(console.error)
  }

  const runSearch = async () => {
    if (!selectedPreset || !selectedPreset.directories?.length || !words.trim() || searching) {
      return
    }
    setResults([])
    setProgress(null)
    setError('')
    setExpanded(new Set())
    setVisibleCount(RESULT_PAGE_SIZE)
    setResultsCollapsed(false)
    setHasSearched(true)
    setSearching(true)
    try {
      await SearchService.Search({
        Directories: selectedPreset.directories ?? [],
        Words: words,
        Recursive: selectedPreset.recursive,
        Include: selectedPreset.include ?? [],
        Exclude: selectedPreset.exclude ?? [],
        IgnoreCase: selectedPreset.ignoreCase,
        FileNameOnly: selectedPreset.fileNameOnly,
        And: selectedPreset.and,
        ScopeFile: selectedPreset.scopeFile,
        FirstMatchOnly: selectedPreset.firstMatchOnly,
        Binary: selectedPreset.binary,
        LineSize: selectedPreset.lineSize,
        TooLargeText: selectedPreset.tooLargeText,
        MemorySize: selectedPreset.memorySize,
        ThreadSize: selectedPreset.threadSize,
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
    setVisibleCount(RESULT_PAGE_SIZE)
    setResultsCollapsed(false)
    setHasSearched(false)
    wordsInputRef.current?.focus()
  }

  const totalMatches = results.reduce((sum, r) => sum + (r.lines?.length ?? 0), 0)

  const openResult = (e: MouseEvent, root: string, relativePath: string) => {
    e.stopPropagation()
    OpenService.OpenResult(root, relativePath).catch((err) => setError(String(err)))
  }

  // Which result's path was just copied; its copy icon shows a checkmark for
  // a moment as feedback.
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const copiedTimerRef = useRef<number | undefined>(undefined)

  const copyPath = (e: MouseEvent, key: string, fullPath: string) => {
    e.stopPropagation()
    Clipboard.SetText(fullPath).then(() => {
      setCopiedKey(key)
      window.clearTimeout(copiedTimerRef.current)
      copiedTimerRef.current = window.setTimeout(() => setCopiedKey(null), 1200)
    }).catch((err) => setError(String(err)))
  }

  return (
    <main className="app">
      <div className="search-form">
        <div className="field-row">
          <div className="input-group input-group--icon input-group--preset">
            {/* Overlaid on the input's left edge (mirroring the search/clear
                buttons overlaid on the right) so preset + words + search read
                as one control; see .preset-select in style.css. */}
            <select
              className="preset-select"
              value={selectedName}
              onChange={(e) => selectPreset(e.target.value)}
              disabled={presets.length === 0}
              aria-label="Preset"
              title="Preset"
            >
              {presets.length === 0 && <option value="">No presets</option>}
              {presets.map((p) => (
                <option key={p.name} value={p.name}>{p.name}</option>
              ))}
            </select>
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
                  {/* fill: Feather icons are outline-only; a solid square
                      reads as "stop" much more strongly than an outlined one */}
                  <FiSquare fill="currentColor" />
                </button>
              ) : (
                <button
                  className="field-btn field-btn-icon"
                  onClick={runSearch}
                  disabled={!selectedPreset || !selectedPreset.directories?.length || !words.trim()}
                  aria-label="Search"
                  title="Search"
                >
                  <FiSearch />
                </button>
              )}
            </div>
          </div>
          {/* Close on top, settings below — stacked to the input's height so
              the window can be closed without the right-click menu. */}
          <div className="icon-btn-stack">
            <button
              type="button"
              className="icon-btn icon-btn--stacked"
              onClick={() => WailsWindow.Close()}
              aria-label="Close"
              title="Close"
            >
              <FiX />
            </button>
            <button
              type="button"
              className="icon-btn icon-btn--stacked"
              onClick={() => SettingsService.OpenWindow().catch(console.error)}
              aria-label="Settings"
              title="Settings"
            >
              <FiSettings />
            </button>
          </div>
        </div>

        {presets.length === 0 && (
          <p className="preset-hint">No presets yet — open Settings (gear) to create one.</p>
        )}
      </div>

      {error && <p className="error">{error}</p>}

      {hasSearchActivity && (
        <button
          type="button"
          className="results-summary"
          onClick={() => setResultsCollapsed((c) => !c)}
          title={resultsCollapsed ? 'Show results' : 'Hide results'}
        >
          <span className={`results-summary-caret${resultsCollapsed ? '' : ' is-open'}`}>&gt;</span>
          <span>
            {searching && <span className="results-status">Searching… </span>}
            <span className="results-fraction">{results.length}/{progress?.filesScanned ?? 0}</span> files
            {totalMatches > 0 && (
              <span className="results-extra"> ({totalMatches} line{totalMatches === 1 ? '' : 's'})</span>
            )}
          </span>
        </button>
      )}

      {hasSearchActivity && !resultsCollapsed && (
        <div className="results" ref={resultsRef}>
          {!searching && results.length === 0 && (
            <p className="results-empty">No matches</p>
          )}
          {results.slice(0, visibleCount).map((r) => {
            const key = r.root + '/' + r.path
            const isOpen = expanded.has(key)
            const lineCount = r.lines?.length ?? 0
            const fullPath = joinPath(r.root, r.relativePath)
            return (
              <div className="result" key={key}>
                <div className="result-header" onClick={() => toggleExpanded(key)}>
                  <span className={`result-caret results-summary-caret${isOpen ? ' is-open' : ''}`}>&gt;</span>
                  <button
                    type="button"
                    className="result-path"
                    onClick={(e) => openResult(e, r.root, r.relativePath)}
                    title={fullPath}
                  >
                    {fullPath}
                  </button>
                  {r.binary && <span className="badge">binary</span>}
                  <span className="result-count">{lineCount}</span>
                  <button
                    type="button"
                    className="result-copy"
                    onClick={(e) => copyPath(e, key, fullPath)}
                    aria-label="Copy full path"
                    title="Copy full path"
                  >
                    {copiedKey === key ? <FiCheck /> : <FiCopy />}
                  </button>
                </div>
                {isOpen && r.lines?.map((line, i) => line && (
                  <div className="result-line" key={i}>
                    <span className="line-pos">{line.row}:{line.col}</span>
                    <span className="line-text">{line.line}</span>
                  </div>
                ))}
              </div>
            )
          })}
          {hasMoreResults && (
            <div className="results-more" ref={sentinelRef}>
              Showing {visibleCount} of {results.length} files
            </div>
          )}
        </div>
      )}

    </main>
  )
}

export default MainWindow
