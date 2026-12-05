<script setup>
import { computed, ref } from 'vue'
import Icon from './Icon.vue'
import { languageName } from '../format.js'

// The filters are links: each one is a search the server runs, so they are right on every page.
const props = defineProps({
  languages: { type: Array, default: () => [] },
  query: { type: String, default: '' },
  lang: { type: String, default: '' },
  // sort is empty on the home page, where nothing is picked yet.
  sort: { type: String, default: '' },
  home: { type: Boolean, default: false },
})

const open = ref(false)

const href = (change) => {
  const v = new URLSearchParams()
  const next = { q: props.query, lang: props.lang, sort: props.sort, ...change }
  if (props.home) {
    next.lang = change.lang ?? ''
    next.sort = change.sort ?? ''
  }
  for (const key of ['q', 'lang', 'sort']) if (next[key]) v.set(key, next[key])
  const s = v.toString()
  return `/search${s ? `?${s}` : ''}`
}

const langOptions = computed(() => [
  { value: '', label: 'All languages' },
  ...props.languages.map((code) => ({ value: code, label: languageName(code) })),
])

const sortOptions = computed(() => {
  const list = [
    { value: 'confirmed', label: 'Most confirmed' },
    { value: 'newest', label: 'Newest' },
  ]
  if (props.query) list.unshift({ value: 'relevance', label: 'Best match' })
  return list
})

const summary = computed(() => {
  const lang = langOptions.value.find((o) => o.value === props.lang)?.label ?? 'All languages'
  const sort = props.home ? 'Recently published' : sortOptions.value.find((o) => o.value === props.sort)?.label ?? 'Newest'
  return `${lang}, ${sort}`
})
</script>

<template>
  <aside class="side" :class="{ open }" aria-label="Filters">
    <button type="button" class="filters-btn" :aria-expanded="open" aria-controls="filter-body" @click="open = !open">
      <Icon name="filter" />
      <span>Filters</span>
      <span class="fsum">{{ summary }}</span>
      <Icon name="chevron-down" :size="14" class="chev" />
    </button>
    <div id="filter-body" class="side-body">
      <div class="fgroup">
        <h2 id="filter-lang" class="fhead">Language</h2>
        <ul class="opts" aria-labelledby="filter-lang">
          <li v-for="option in langOptions" :key="option.value">
            <a
              class="opt"
              :href="href({ lang: option.value })"
              :aria-current="lang === option.value ? 'true' : undefined"
            ><span class="radio" aria-hidden="true"></span><span>{{ option.label }}</span></a>
          </li>
        </ul>
      </div>
      <div class="fgroup">
        <h2 id="filter-sort" class="fhead">Sort</h2>
        <ul class="opts" aria-labelledby="filter-sort">
          <li v-for="option in sortOptions" :key="option.value">
            <a
              class="opt"
              :href="href({ sort: option.value })"
              :aria-current="(home ? 'newest' : sort) === option.value ? 'true' : undefined"
            ><span class="radio" aria-hidden="true"></span><span>{{ option.label }}</span></a>
          </li>
        </ul>
      </div>
      <p v-if="!home && (lang || (query ? sort !== 'relevance' : sort !== 'newest'))" class="side-foot">
        <a :href="href({ lang: '', sort: '' })">Reset filters</a>
      </p>
      <p v-if="home" class="side-foot"><a href="/search">Browse every guide</a></p>
    </div>
  </aside>
</template>
