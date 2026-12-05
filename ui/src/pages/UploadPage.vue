<script setup>
import { computed, inject, onMounted, ref } from 'vue'
import HumanCheck from '../components/HumanCheck.vue'
import Icon from '../components/Icon.vue'
import { withCaptcha } from '../captcha.js'
import { languageName, maxFileBytes, maxFileLabel, signInLink } from '../format.js'

const props = defineProps({ data: { type: Object, required: true } })
const page = inject('page')

const input = ref(null)
const file = ref(null)
const dragging = ref(false)
const sending = ref(false)
const tooLarge = computed(() => file.value !== null && file.value.size > maxFileBytes)
const languages = computed(() => (props.data.languages ?? []).map(languageName).join(' or '))

const size = (bytes) => (bytes >= 1024 * 1024 ? `${(bytes / (1024 * 1024)).toFixed(1)} MB` : `${Math.max(1, Math.round(bytes / 1024))} KB`)

// The file input covers the whole drop area, so choosing and dropping are both the browser's own.
const pick = (event) => {
  file.value = event.target.files[0] ?? null
  dragging.value = false
}
const clear = () => {
  if (input.value) input.value.value = ''
  file.value = null
}
const send = (event) => {
  if (tooLarge.value) {
    event.preventDefault()
    return
  }
  withCaptcha(event)
  if (!event.defaultPrevented) sending.value = true
}

// Coming back to this page from the browser's cache must not leave it stuck on "Publishing".
onMounted(() => {
  window.addEventListener('pageshow', (event) => {
    if (event.persisted) sending.value = false
  })
})

const steps = [
  { title: 'Check shape and size', text: 'Damaged, hand-edited or oversized files are refused.' },
  { title: 'Leave out personal fixes', text: 'What you typed in BookOrbit stays with you.' },
  { title: 'Write a clean copy', text: 'The hub only ever serves its own copy.' },
  { title: 'Look for duplicates', text: 'Matched by the book’s text, not its title.' },
  { title: 'Publish, or hold for a moderator', text: 'Some guides wait for a person to look.' },
]
</script>

<template>
  <div class="wrap page">
    <header class="page-head">
      <div>
        <h1>Publish a guide</h1>
        <p>Share a guide you built in BookOrbit so other readers of the same book can use it.</p>
      </div>
    </header>

    <div class="pgrid">
      <section v-if="!page.user" class="card gate" aria-labelledby="gate">
        <span class="empty-ico"><Icon name="lock" :size="20" /></span>
        <h2 id="gate">Sign in to publish</h2>
        <p>Publishing needs a GitHub account that is at least a month old, so that spam is costly and every guide has somebody behind it.</p>
        <a class="btn btn-primary" :href="signInLink('/upload')"><Icon name="github" />Sign in with GitHub</a>
      </section>

      <form
        v-else
        class="card pform"
        method="post"
        action="/upload"
        enctype="multipart/form-data"
        aria-labelledby="guide-file"
        :aria-busy="sending"
        @submit="send"
      >
        <h2 id="guide-file" class="visually-hidden">Guide file</h2>
        <input type="hidden" name="csrf" :value="page.csrf">
        <input type="hidden" name="cf-turnstile-response" value="">
        <p class="lead">In BookOrbit, open the book and choose <strong>Story guide › Export</strong>. Then add the <code>.storyguide</code> file here.</p>

        <div class="drop" :class="{ dragging, filled: file, bad: tooLarge }">
          <input
            id="file"
            ref="input"
            name="file"
            type="file"
            accept=".storyguide,application/gzip,application/json"
            aria-label="Guide file"
            required
            :aria-describedby="tooLarge ? 'file-hint file-error' : 'file-hint'"
            @change="pick"
            @dragenter="dragging = true"
            @dragleave="dragging = false"
            @drop="dragging = false"
          >
          <template v-if="file">
            <span class="drop-ico"><Icon name="file" :size="20" /></span>
            <span class="drop-file">
              <span class="mono">{{ file.name }}</span>
              <span id="file-hint" class="drop-h">{{ size(file.size) }}. Drop another file or click to replace it.</span>
            </span>
            <button type="button" class="btn btn-sm btn-ghost drop-x" @click="clear"><Icon name="x" :size="15" />Remove</button>
          </template>
          <template v-else>
            <span class="drop-ico"><Icon name="upload" :size="20" /></span>
            <label class="drop-t" for="file">Drop a <span class="mono">.storyguide</span> file here, or <u>browse</u></label>
            <p id="file-hint" class="drop-h">Up to {{ maxFileLabel }}. Books in {{ languages }}.</p>
          </template>
        </div>

        <p v-if="tooLarge" id="file-error" class="err" role="alert"><Icon name="alert" />This file is larger than {{ maxFileLabel }}.</p>
        <HumanCheck />

        <div v-if="sending" class="busy-box" role="status">
          <progress aria-label="Sending the file"></progress>
          <p class="muted small">Checking the file. This takes a few seconds.</p>
        </div>
        <div class="pform-foot">
          <span class="muted small">Publishing as <strong>@{{ page.user.login }}</strong></span>
          <button type="submit" class="btn btn-primary btn-lg" :disabled="tooLarge || sending">
            <Icon :name="sending ? 'spinner' : 'upload'" />{{ sending ? 'Publishing' : 'Publish guide' }}
          </button>
        </div>
      </form>

      <div class="pside">
        <section class="card card-pad" aria-labelledby="next">
          <h2 id="next">What happens to the file</h2>
          <ol class="steps">
            <li v-for="(step, i) in steps" :key="step.title">
              <span class="step-n">{{ i + 1 }}</span>
              <span>{{ step.title }}<small>{{ step.text }}</small></span>
            </li>
          </ol>
        </section>
        <section class="card card-pad" aria-labelledby="rules">
          <div class="card-head">
            <h2 id="rules">Rules</h2>
            <a class="tb-link" href="/about#rules">All rules<Icon name="chevron-right" :size="14" /></a>
          </div>
          <ul class="dots">
            <li>The hub reads every part of the file and refuses files that are damaged, changed by hand, too large, or hold data the guide never uses.</li>
            <li>Fixes you made in BookOrbit are left out: they are your own, and the hub never keeps text people typed.</li>
            <li>The hub writes the guide out anew and only ever serves its own copy, never the raw file you sent.</li>
            <li>A copy of a guide that is already here is refused. An approved replacement takes the place of your earlier guide for the same book.</li>
            <li>A guide with web addresses in it, or that names people before the book does, waits for a moderator.</li>
          </ul>
        </section>
      </div>
    </div>
  </div>
</template>
