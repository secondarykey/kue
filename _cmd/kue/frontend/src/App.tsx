import MainWindow from './MainWindow'
import SettingsWindow from './SettingsWindow'

// main.go opens the settings window at /?window=settings (see
// SettingsService.OpenWindow); every other window (currently just the main
// search window) loads / with no query string.
const windowType = new URLSearchParams(window.location.search).get('window')

// Stamped on <html> so style.css can style per window — the main window has
// a fully transparent background (BackgroundTypeTransparent in main.go),
// the settings window stays opaque.
document.documentElement.dataset.window = windowType === 'settings' ? 'settings' : 'main'

function App() {
  return windowType === 'settings' ? <SettingsWindow /> : <MainWindow />
}

export default App
