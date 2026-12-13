import { useEffect, useRef } from 'react'
import { Events, Window as WailsWindow } from '@wailsio/runtime'
import MainWindow from './MainWindow'
import SettingsWindow from './SettingsWindow'

// main.go opens the settings window at /?window=settings (see
// SettingsService.OpenWindow); every other window (currently just the main
// search window) loads / with no query string.
const windowType = new URLSearchParams(window.location.search).get('window')

// Stamped on <html> so style.css can style per window — the main window can
// have a fully transparent background (BackgroundTypeTransparent in
// main.go), the settings window stays opaque.
document.documentElement.dataset.window = windowType === 'settings' ? 'settings' : 'main'

// The main window's appearance settings (transparent-glass look, size
// mode). Seeded with the Config defaults so the first paint doesn't flash a
// different look; MainWindow re-stamps them from the persisted Config on
// load and on every settings:changed event, which is what makes the
// settings toggles apply live.
document.documentElement.dataset.transparent = 'true'
document.documentElement.dataset.size = 'big'

// F12 opens DevTools in whichever window has focus — the browser-native
// context menu that normally exposes "Inspect" is disabled in main.go, and
// the old right-click window menu is gone (closing has its own button,
// minimizing is left to the OS).
window.addEventListener('keydown', (e) => {
  if (e.key === 'F12') {
    e.preventDefault()
    WailsWindow.OpenDevTools()
  }
})

function App() {
  // On Windows, WebView2 can lose the IME (TSF) context when the window is
  // deactivated and reactivated: Japanese input stops converting in the
  // focused field. Refocusing the same element does NOT rebuild the
  // context, but moving focus through another input does — so when Go
  // reports the window regained focus (window:focus, emitted from
  // events.Windows.WindowSetFocus in main.go / SettingsService), focus is
  // bounced through this off-screen input and back, restoring the caret.
  const hiddenFocusRef = useRef<HTMLInputElement>(null)
  const composingRef = useRef(false)

  useEffect(() => {
    // Moving focus mid-composition would corrupt the text being converted.
    const onCompositionStart = () => { composingRef.current = true }
    const onCompositionEnd = () => { composingRef.current = false }
    window.addEventListener('compositionstart', onCompositionStart)
    window.addEventListener('compositionend', onCompositionEnd)

    const off = Events.On('window:focus', () => {
      // The event is app-wide; only the window that actually has focus
      // should react.
      if (!document.hasFocus() || composingRef.current) {
        return
      }
      const active = document.activeElement
      // Only text fields have an IME context (and setSelectionRange throws
      // on non-text input types).
      const isTextField = active instanceof HTMLTextAreaElement
        || (active instanceof HTMLInputElement && active.type === 'text')
      if (!isTextField || active === hiddenFocusRef.current || !hiddenFocusRef.current) {
        return
      }
      const field = active as HTMLInputElement | HTMLTextAreaElement
      const start = field.selectionStart
      const end = field.selectionEnd
      const relay = hiddenFocusRef.current
      relay.focus()
      requestAnimationFrame(() => {
        // The relay isn't readOnly (see below), so drop anything typed
        // into it during this frame.
        relay.value = ''
        // A click elsewhere since the bounce began has already moved focus
        // on; don't steal it back.
        if (document.activeElement !== relay) {
          return
        }
        field.focus()
        if (start !== null && end !== null) {
          field.setSelectionRange(start, end)
        }
      })
    })
    return () => {
      off()
      window.removeEventListener('compositionstart', onCompositionStart)
      window.removeEventListener('compositionend', onCompositionEnd)
    }
  }, [])

  return (
    <>
      {windowType === 'settings' ? <SettingsWindow /> : <MainWindow />}
      {/* Relay target for the IME focus reset above: off-screen and outside
          the Tab order, it exists only to be focused for one frame.
          Must NOT be readOnly: since Wails v3.0.0 refocuses the WebView on
          every activation, Chromium disables IME on a readOnly field and the
          disabled state sticks to the field focus returns to. */}
      <input
        ref={hiddenFocusRef}
        type="text"
        tabIndex={-1}
        aria-hidden="true"
        autoComplete="off"
        style={{
          position: 'fixed',
          top: '-9999px',
          left: '-9999px',
          width: 0,
          height: 0,
          opacity: 0,
          pointerEvents: 'none',
        }}
      />
    </>
  )
}

export default App
