import { useState } from 'react'
import { Dialogs } from '@wailsio/runtime'
import { SearchService } from '../bindings/kue-desktop/services'
import type { Result } from '../bindings/kue/models'

function App() {
  const [directory, setDirectory] = useState('')
  const [words, setWords] = useState('')
  const [recursive, setRecursive] = useState(true)
  const [results, setResults] = useState<Result[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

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
    if (!directory || !words.trim()) {
      return
    }
    setLoading(true)
    setError('')
    try {
      const res = await SearchService.Search({ Directory: directory, Words: words, Recursive: recursive })
      setResults((res ?? []).filter((r): r is Result => r !== null))
    } catch (err) {
      setError(String(err))
      setResults(null)
    } finally {
      setLoading(false)
    }
  }

  const totalMatches = results?.reduce((sum, r) => sum + (r.lines?.length ?? 0), 0) ?? 0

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
          <button className="btn btn-primary" onClick={runSearch} disabled={loading || !directory || !words.trim()}>
            {loading ? 'Searching…' : 'Search'}
          </button>
        </div>
      </div>

      {error && <p className="error">{error}</p>}

      {results !== null && (
        <div className="results">
          <p className="results-summary">
            {results.length} file{results.length === 1 ? '' : 's'}, {totalMatches} match{totalMatches === 1 ? '' : 'es'}
          </p>
          {results.map((r) => (
            <div className="result" key={r.path}>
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
