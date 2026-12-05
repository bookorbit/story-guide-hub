<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { count, languageList } from '../format.js'

defineProps({ data: { type: Object, required: true } })

const sections = [
  ['how', 'How it works'],
  ['checks', 'What the hub checks'],
  ['rules', 'Rules and limits'],
  ['privacy', 'Privacy'],
  ['takedown', 'Takedown'],
]

// The contents list marks the section being read.
const current = ref(window.location.hash.slice(1) || 'how')
let observer = null
onMounted(() => {
  if (!('IntersectionObserver' in window)) return
  observer = new IntersectionObserver(
    (entries) => {
      const seen = entries.filter((e) => e.isIntersecting).sort((a, b) => a.boundingClientRect.top - b.boundingClientRect.top)
      if (seen.length) current.value = seen[0].target.id
    },
    { rootMargin: '-20% 0px -60% 0px' },
  )
  for (const [id] of sections) {
    const el = document.getElementById(id)
    if (el) observer.observe(el)
  }
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <div class="wrap page">
    <header class="page-head">
      <div>
        <h1>How it works</h1>
        <p>What the hub does with a guide, and the rules for publishing one.</p>
      </div>
    </header>

    <div class="about">
      <nav class="toc" aria-label="On this page">
        <a v-for="[id, label] in sections" :key="id" :href="`#${id}`" :aria-current="current === id ? 'true' : undefined">{{ label }}</a>
      </nav>

      <div class="prose">
        <section class="card">
          <p>
            A story guide tells you who is who in a book, where things happen, how people are tied to each other, and what each chapter told you, never past the page you are on.
            <a href="https://bookorbit.app" rel="noopener">BookOrbit</a> builds them with AI models. Building one takes time and money, so readers share them here.
          </p>
        </section>

        <section id="how" class="card" aria-labelledby="how-h">
          <h2 id="how-h">How it works</h2>
          <ol>
            <li>Somebody builds a guide in BookOrbit, exports it as a <code>.storyguide</code> file, and publishes it here.</li>
            <li>You download it and import it in BookOrbit, which compares it with your own copy of the book. It only uses the guide when the text fits, and tells you when chapters are missing.</li>
          </ol>
          <p>A guide file holds no text of the book: only names, the sentences a model wrote, and numbers that mark places in the book.</p>
        </section>

        <section id="checks" class="card" aria-labelledby="checks-h">
          <h2 id="checks-h">What the hub checks</h2>
          <ul class="dots">
            <li>Every part of every file, by the same rules as BookOrbit and stricter: damaged files, files changed by hand, and files that carry data the guide never uses are refused.</li>
            <li>The hub writes each guide out anew and serves only its own copy. Fixes people made are left out.</li>
            <li>Copies are refused, even with a few lines changed. Guides are grouped by the text of their book, not by its title.</li>
            <li>Guides with web or email addresses in them, or whose lines name people before the book does, wait for a moderator.</li>
          </ul>
          <p>The checks cannot tell whether a guide is right. Read the confirmed count, and report guides that are wrong.</p>
        </section>

        <section id="rules" class="card" aria-labelledby="rules-h">
          <h2 id="rules-h">Rules and limits</h2>
          <ul class="dots">
            <li>Publishing, confirming, and reporting need a GitHub account at least {{ data.minAgeDays }} days old.</li>
            <li>One public guide per person per book. If a replacement needs review, the current guide stays public until approval. A book can have up to {{ data.maxPerBook }} guides.</li>
            <li>Story guides are available for books in: {{ languageList(data.languages) }}.</li>
            <li>Reports from {{ data.reportsToHide }} different people hide a guide until a moderator looks at it.</li>
            <li>Each address may publish {{ count(data.uploadsPerIPDay) }} guides and download {{ count(data.downloadsPerIPDay) }} a day; each person may publish {{ count(data.uploadsPerUserHour) }} an hour and {{ count(data.uploadsPerUserDay) }} a day.</li>
            <li>Spam, offensive content, and guides made to mislead are removed, and their publishers banned.</li>
          </ul>
        </section>

        <section id="privacy" class="card" aria-labelledby="privacy-h">
          <h2 id="privacy-h">Privacy</h2>
          <ul class="dots">
            <li>The hub keeps your GitHub id, name, picture address, and the day your account was made, your guides, and what you confirmed or reported.</li>
            <li>It never keeps a GitHub key, and never stores your address: addresses are only kept in memory, to apply limits.</li>
            <li>The human check is <a href="https://www.cloudflare.com/products/turnstile/" rel="noopener">Cloudflare Turnstile</a>, which Cloudflare runs. GitHub serves publishers' pictures.</li>
            <li>The only cookies are the ones that keep you signed in.</li>
          </ul>
        </section>

        <section id="takedown" class="card" aria-labelledby="takedown-h">
          <h2 id="takedown-h">Takedown requests</h2>
          <p v-if="data.contact">
            To have a guide removed, for copyright or any other reason, write to
            <a :href="`mailto:${data.contact}`">{{ data.contact }}</a> with the address of its page.
          </p>
          <p v-else>To have a guide removed, for copyright or any other reason, report it on its page.</p>
        </section>
      </div>
    </div>
  </div>
</template>
