import { Dialogs } from '@wailsio/runtime'

// Native dialogs go through these wrappers. Wails attaches a dialog opened from
// the frontend to the calling window, so it is modal once shown; `opening`
// covers the gap before that, where a second click would open another one.
let opening = false

async function once(open: () => Promise<string>): Promise<string> {
  if (opening) {
    return ''
  }
  opening = true
  try {
    return (await open()) ?? ''
  } catch (err) {
    // Windows only: cancelling a file dialog rejects instead of returning ''.
    if (String((err as Error)?.message ?? err).includes('cancelled by user')) {
      return ''
    }
    throw err
  } finally {
    opening = false
  }
}

// Picks one file or directory. '' if cancelled or a dialog is already open.
export const openFile = (options: Dialogs.OpenFileDialogOptions & { AllowsMultipleSelection?: false }) =>
  once(() => Dialogs.OpenFile(options))

// Returns the label of the pressed button, or '' if a dialog is already open.
export const question = (options: Dialogs.MessageDialogOptions) => once(() => Dialogs.Question(options))
