import { Window as WailsWindow } from '@wailsio/runtime'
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
  return windowType === 'settings' ? <SettingsWindow /> : <MainWindow />
}

export default App
