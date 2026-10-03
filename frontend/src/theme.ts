// Theme is a per-device UI preference (item 6), not app state: it lives in
// localStorage in the embedded WebView, not the Go backend/SQLite, and
// never needs to sync across machines.
export type Theme = 'dark' | 'light'

const STORAGE_KEY = 'catchup-theme'

export function getStoredTheme(): Theme {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    return v === 'light' ? 'light' : 'dark'
  } catch {
    return 'dark' // private/blocked storage — fall back to the app's default look
  }
}

export function setStoredTheme(theme: Theme) {
  document.documentElement.dataset.theme = theme
  try {
    localStorage.setItem(STORAGE_KEY, theme)
  } catch {
    // best-effort — the toggle still works for the rest of this session
  }
}

export function applyStoredTheme() {
  document.documentElement.dataset.theme = getStoredTheme()
}
