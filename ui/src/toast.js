import { ref } from 'vue'

// One short message at a time, shown by the Toast component and read out politely.
export const toast = ref('')
let timer = 0

export function showToast(text) {
  toast.value = text
  window.clearTimeout(timer)
  timer = window.setTimeout(() => {
    toast.value = ''
  }, 2200)
}

export async function copyText(text, what) {
  try {
    await navigator.clipboard.writeText(text)
    showToast(`Copied ${what}`)
  } catch {
    showToast('Copying is not available here')
  }
}
