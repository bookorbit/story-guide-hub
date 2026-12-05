import { ref } from 'vue'

const KEY = 'bookorbit-catalog-mode'

function initialMode() {
  try {
    return window.localStorage.getItem(KEY) === 'cards' ? 'cards' : 'table'
  } catch {
    return 'table'
  }
}

export const catalogMode = ref(initialMode())

export function setCatalogMode(mode) {
  catalogMode.value = mode === 'cards' ? 'cards' : 'table'
  try {
    window.localStorage.setItem(KEY, catalogMode.value)
  } catch {
    // Ignore when storage is unavailable.
  }
}
