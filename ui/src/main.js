import { createApp } from 'vue'
import './fonts.css'
import './styles.css'
import './community.css'
import App from './App.vue'
import { initTheme, toggleTheme } from './theme.js'

initTheme()

// The server puts everything a page shows into this element. There is no API to call: links load
// pages and forms are ordinary forms, so every check on the server applies as it is.
const root = document.getElementById('app')
const page = JSON.parse(root.dataset.page)

createApp(App, { page }).mount(root)

// The page is drawn after the browser looked for the anchor in the address, so look again.
if (window.location.hash) {
  document.getElementById(window.location.hash.slice(1))?.scrollIntoView()
}

// A notice is said once: take it out of the address so a reload or a shared link does not repeat it.
const address = new URL(window.location.href)
if (address.searchParams.has('notice')) {
  address.searchParams.delete('notice')
  window.history.replaceState(window.history.state, '', address.pathname + address.search + address.hash)
}

// Shortcuts: "/" focuses the search field; "t" toggles light and dark.
document.addEventListener('keydown', (event) => {
  if (event.metaKey || event.ctrlKey || event.altKey) return
  const target = event.target
  if (target && (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.tagName === 'SELECT' || target.isContentEditable)) {
    return
  }
  if (event.key === '/') {
    const input = document.getElementById('header-query')
    if (input) {
      event.preventDefault()
      input.focus()
      input.select()
    }
  } else if (event.key === 't' || event.key === 'T') {
    toggleTheme()
  }
})
