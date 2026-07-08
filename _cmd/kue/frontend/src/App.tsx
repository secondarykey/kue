import MainWindow from './MainWindow'
import SettingsWindow from './SettingsWindow'

// main.go opens the settings window at /?window=settings (see
// SettingsService.OpenWindow); every other window (currently just the main
// search window) loads / with no query string.
function App() {
  const windowType = new URLSearchParams(window.location.search).get('window')
  return windowType === 'settings' ? <SettingsWindow /> : <MainWindow />
}

export default App
