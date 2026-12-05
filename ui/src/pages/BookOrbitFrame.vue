<script setup>
import { inject, onBeforeUnmount, onMounted, ref } from 'vue'
import { maxFileBytes } from '../format.js'

const page = inject('page')
const box = ref(null)
const params = new URLSearchParams(window.location.hash.slice(1))
const origin = params.get('origin')
const channel = params.get('channel')
const widgetSize = params.get('layout') === 'compact' ? 'compact' : 'flexible'
const parent = window.parent
let busy = false
let widget
let pendingCheck
let publishRequest

function send(kind, data = {}) {
  parent.postMessage({ channel, kind, ...data }, origin)
}

async function form(route, body, grant) {
  const headers = grant ? { Authorization: `Bearer ${grant}` } : {}
  const response = await fetch(`/bookorbit/${route}`, {
    method: 'POST', credentials: 'omit', cache: 'no-store', redirect: 'error',
    headers, body, signal: AbortSignal.timeout(65_000),
  })
  const doc = new DOMParser().parseFromString(await response.text(), 'text/html')
  const page = JSON.parse(doc.getElementById('app')?.dataset.page ?? '{}')
  const data = page.data ?? {}
  const retryAfter = Number(response.headers.get('Retry-After'))
  return {
    status: response.status, data,
    retryAfter: response.status === 429 && Number.isSafeInteger(retryAfter) && retryAfter > 0 ? retryAfter : undefined,
  }
}

function finishCheck(token, error = 'captcha') {
  if (!pendingCheck) return
  const { resolve, reject, timer } = pendingCheck
  pendingCheck = null
  window.clearTimeout(timer)
  send('challenge', { id: publishRequest, visible: false })
  if (token) resolve(token)
  else reject(new Error(error))
}

function check(id) {
  return new Promise((resolve, reject) => {
    publishRequest = id
    const timer = window.setTimeout(() => finishCheck(null), 120_000)
    pendingCheck = { resolve, reject, timer }
    if (window.turnstile && widget !== undefined) {
      window.turnstile.reset(widget)
      window.turnstile.execute(widget)
    }
  })
}

async function receive(event) {
  if (event.source !== parent || event.origin !== origin || event.data?.channel !== channel || busy) return
  const { kind, id, pair, proof, grant, file, guide } = event.data
  busy = true
  try {
    let result
    switch (kind) {
    case 'start':
      result = await form(kind, new URLSearchParams({ origin }))
      break
    case 'redeem':
      result = await form(kind, new URLSearchParams({ pair, proof }))
      break
    case 'status':
      result = await form(kind, new URLSearchParams({ guide }), grant)
      break
    case 'publish': {
      if (!(file instanceof Blob) || file.size === 0 || file.size > maxFileBytes) {
        send('result', { id, status: 413 })
        return
      }
      const body = new FormData()
      body.append('cf-turnstile-response', await check(id))
      body.append('file', file, 'guide.storyguide')
      result = await form(kind, body, grant)
      break
    }
    default:
      return
    }
    send('result', { id, ...result })
  } catch (error) {
    send('result', { id, status: error.message === 'captcha' ? 428 : 503 })
  } finally {
    busy = false
  }
}

onMounted(() => {
  if (parent === window || !origin || !/^https?:\/\//.test(origin) || !channel || !/^[a-f0-9]{32}$/.test(channel)) return
  document.documentElement.classList.add('bookorbit-frame')
  window.history.replaceState(null, '', window.location.pathname)
  window.addEventListener('message', receive)
  const draw = () => {
    widget = window.turnstile.render(box.value, {
      sitekey: page.siteKey, action: page.captcha, execution: 'execute', appearance: 'interaction-only',
      size: widgetSize, 'response-field': false,
      callback: (token) => finishCheck(token),
      'error-callback': () => finishCheck(null),
      'expired-callback': () => finishCheck(null),
      'timeout-callback': () => finishCheck(null),
      'before-interactive-callback': () => send('challenge', { id: publishRequest, visible: true }),
    })
    if (pendingCheck) window.turnstile.execute(widget)
  }
  if (window.turnstile) draw()
  else window.hubCaptchaLoad = draw
  send('ready')
})

onBeforeUnmount(() => window.removeEventListener('message', receive))
</script>

<template>
  <div ref="box"></div>
</template>
