import { ref } from 'vue'
import { theme } from './theme.js'

// The one human check on a page serves every form on it that asks for one. A token counts once,
// so a new one is fetched after each use.
export const captchaMissing = ref(false)

let widget = null

export function drawCaptcha(element, sitekey, action) {
  const draw = () => {
    widget = window.turnstile.render(element, {
      sitekey,
      action,
      theme: theme.value === 'dark' ? 'dark' : 'light',
      size: 'flexible',
      'response-field': false,
      callback: () => {
        captchaMissing.value = false
      },
    })
  }
  if (window.turnstile) draw()
  else window.hubCaptchaLoad = draw
}

// Puts the token into the form being sent, or holds the form back until the check is done.
export function withCaptcha(event) {
  const token = widget !== null && window.turnstile ? window.turnstile.getResponse(widget) : ''
  if (!token) {
    event.preventDefault()
    captchaMissing.value = true
    return
  }
  event.target.querySelector('input[name="cf-turnstile-response"]').value = token
  window.setTimeout(() => window.turnstile.reset(widget), 0)
}
