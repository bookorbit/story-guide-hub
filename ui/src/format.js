export const count = (n) => n.toLocaleString('en-US')

export const plural = (n, one, many) => (n === 1 ? one : many)

export const counted = (n, one, many) => `${count(n)} ${plural(n, one, many)}`

// The largest file the hub takes, as guidefile.MaxFileBytes says.
export const maxFileBytes = 2 * 1024 * 1024
export const maxFileLabel = '2 MB'

const names = (() => {
  try {
    return new Intl.DisplayNames(['en'], { type: 'language' })
  } catch {
    return null
  }
})()

// languageName is the English name of a language code, or the code itself when it has none.
export function languageName(code) {
  if (!code) return ''
  try {
    const name = names?.of(code)
    if (name && name.toLowerCase() !== code.toLowerCase()) return name
  } catch {
    // An odd code falls through to itself.
  }
  return code.toUpperCase()
}

export const languageList = (codes) => (codes ?? []).map(languageName).join(', ')

// states are the guide states somebody can still act on, as they are shown.
export const states = {
  active: { label: 'Public', tone: 'ok', action: 'Inspect' },
  held: { label: 'Held for a moderator', tone: 'warn', action: 'Review' },
  hidden: { label: 'Hidden', tone: 'bad', action: 'Inspect' },
  removed: { label: 'Withdrawn', tone: 'neutral', action: 'Review' },
  replaced: { label: 'Replaced', tone: 'neutral', action: 'Review' },
}

export const signInLink = (back) => `/signin?return=${encodeURIComponent(back)}`

// byline joins a book's authors, series and language into one line of parts.
export function byline(book) {
  return [book.authors?.join(', '), book.series, languageName(book.language)].filter(Boolean)
}

const months = { jan: 0, feb: 1, mar: 2, apr: 3, may: 4, jun: 5, jul: 6, aug: 7, sep: 8, oct: 9, nov: 10, dec: 11 }

// dayValue turns a day the server wrote as "2 Jan 2006" into a number that sorts.
export function dayValue(text) {
  const m = /^(\d{1,2}) ([A-Za-z]{3}) (\d{4})$/.exec(text ?? '')
  if (!m) return 0
  return Number(m[3]) * 10000 + (months[m[2].toLowerCase()] ?? 0) * 100 + Number(m[1])
}

// openRow follows a table row's link when the row itself is clicked, not something in it.
export function openRow(event, href) {
  if (event.defaultPrevented || event.button !== 0) return
  if (event.target.closest('a, button, input, label, select, summary, form')) return
  if (window.getSelection?.().toString()) return
  if (event.metaKey || event.ctrlKey || event.shiftKey) {
    window.open(href, '_blank', 'noopener')
    return
  }
  window.location.href = href
}
