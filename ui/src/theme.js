import { ref } from 'vue'

const STORAGE_KEY = 'bookorbit-theme'

export const theme = ref('light')

function readStored() {
  try {
    const v = window.localStorage.getItem(STORAGE_KEY)
    return v === 'dark' || v === 'light' ? v : null
  } catch {
    return null
  }
}

function writeStored(value) {
  try {
    window.localStorage.setItem(STORAGE_KEY, value)
  } catch {
    // Storage may be disabled in private browsing.
  }
}

function systemTheme() {
  return window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

export function applyTheme(next) {
  theme.value = next
  document.documentElement.setAttribute('data-theme', next)
}

export function initTheme() {
  const stored = readStored()
  applyTheme(stored ?? systemTheme())
  const mq = window.matchMedia?.('(prefers-color-scheme: dark)')
  mq?.addEventListener?.('change', (e) => {
    if (!readStored()) {
      applyTheme(e.matches ? 'dark' : 'light')
    }
  })
}

export function toggleTheme() {
  const next = theme.value === 'dark' ? 'light' : 'dark'
  writeStored(next)
  const root = document.documentElement
  root.classList.add('theme-switching')
  applyTheme(next)
  void root.offsetHeight
  root.classList.remove('theme-switching')
}
