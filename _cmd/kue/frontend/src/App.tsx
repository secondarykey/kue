import { useEffect, useRef, useState } from 'react'
import { Dialogs, Events } from '@wailsio/runtime'
import { SearchService } from '../bindings/kue-desktop/services'
import type { Result } from '../bindings/kue/models'
import type { ProgressEvent as SearchProgress } from '../bindings/kue-desktop/services/models'

function App() {
  const [directory, setDirectory] = useState('')
  const [words, setWords] = useState('')
  const [recursive, setRecursive] = useState(true)
  const [results, setResults] = useState<Result[]>([])
  const [searching, setSearching] = useState(false)
  const [progress, setProgress] = useState<SearchProgress | null>(null)
  const [error, setError] = useState('')

  // Results/progress arrive as events, not as the Search() return value (a
  // search over a big tree can find far more than fits comfortably in one
  // RPC response), so subscribe once for the lifetime of the app.
  const searchingRef = useRef(searching)
  searchingRef.current = searching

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

  const runSearch = async () => {
    if (!directory || !words.trim() || searching) {
      return
    }
    setResults([])
    setProgress(null)
    setError('')
    setSearching(true)
    try {
      await SearchService.Search({ Directory: directory, Words: words, Recursive: recursive })
    } catch (err) {
      setError(String(err))
      setSearching(false)
    }
  }

  const cancelSearch = () => {
    SearchService.Cancel().catch(console.error)
  }

  const totalMatches = results.reduce((sum, r) => sum + (r.lines?.length ?? 0), 0)

  return (
    <main className="app">
      <h1 className="app-title">kue</h1>

      <div className="search-form">
        <div className="field-row">
          <input
            className="field"
            type="text"
            value={directory}
            placeholder="Directory to search"
            readOnly
          />
          <button className="btn" onClick={pickDirectory}>Browse…</button>
        </div>

        <div className="field-row">
          <input
            className="field"
            type="text"
            value={words}
            onChange={(e) => setWords(e.target.value)}
            onKeyDown={(e) => e.key === 'Enter' && runSearch()}
            placeholder="Words to find (space separated)"
          />
          <label className="checkbox">
            <input
              type="checkbox"
              checked={recursive}
              onChange={(e) => setRecursive(e.target.checked)}
            />
            Recursive
          </label>
          {searching ? (
            <button className="btn" onClick={cancelSearch}>Cancel</button>
          ) : (
            <button className="btn btn-primary" onClick={runSearch} disabled={!directory || !words.trim()}>
              Search
            </button>
          )}
        </div>
      </div>

      {error && <p className="error">{error}</p>}

      {(searching || results.length > 0) && (
        <div className="results">
          <p className="results-summary">
            {searching ? 'Searching… ' : ''}
            {results.length} file{results.length === 1 ? '' : 's'}, {totalMatches} match{totalMatches === 1 ? '' : 'es'}
            {progress && !progress.complete && ` (${progress.filesScanned} scanned)`}
          </p>
          {results.map((r) => (
            <div className="result" key={r.root + '/' + r.path}>
              <div className="result-path">{r.relativePath}{r.binary && <span className="badge">binary</span>}</div>
              {r.lines?.map((line, i) => line && (
                <div className="result-line" key={i}>
                  <span className="line-pos">{line.row}:{line.col}</span>
                  <span className="line-text">{line.line}</span>
                </div>
              ))}
            </div>
          ))}
        </div>
      )}
    </main>
  )
}

export default App
