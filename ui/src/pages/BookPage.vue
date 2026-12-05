<script setup>
import { computed, ref } from 'vue'
import Avatar from '../components/Avatar.vue'
import CopyChip from '../components/CopyChip.vue'
import CoverTile from '../components/CoverTile.vue'
import CoverageMeter from '../components/CoverageMeter.vue'
import Icon from '../components/Icon.vue'
import ModelList from '../components/ModelList.vue'
import { byline, count, dayValue, openRow, plural } from '../format.js'

const props = defineProps({ data: { type: Object, required: true } })

const guides = computed(() => props.data.guides ?? [])

// The columns a reader can sort by. Every guide of the book is on this page, so the sort is exact.
const columns = [
  { key: 'people', label: 'People', value: (g) => g.people },
  { key: 'places', label: 'Places', value: (g) => g.places },
  { key: 'summaries', label: 'Summaries', title: 'Chapter summaries', value: (g) => g.summaries },
  { key: 'coverage', label: 'Coverage', value: (g) => g.coverage },
  { key: 'built', label: 'Built', value: (g) => dayValue(g.builtOn) },
  { key: 'confirmations', label: 'Confirmed', value: (g) => g.confirmations },
  { key: 'downloads', label: 'Downloads', value: (g) => g.downloads },
]
const byKey = Object.fromEntries(columns.map((c) => [c.key, c]))

const sortKey = ref('')
const sortDir = ref('desc')

const sorted = computed(() => {
  if (!sortKey.value) return guides.value
  const value = byKey[sortKey.value].value
  const dir = sortDir.value === 'asc' ? 1 : -1
  return guides.value
    .map((g, i) => ({ g, i }))
    .sort((a, b) => (value(a.g) - value(b.g)) * dir || a.i - b.i)
    .map((x) => x.g)
})

const sortBy = (key) => {
  if (sortKey.value === key) {
    sortDir.value = sortDir.value === 'desc' ? 'asc' : 'desc'
  } else {
    sortKey.value = key
    sortDir.value = 'desc'
  }
}
const ariaSort = (key) => (sortKey.value === key ? (sortDir.value === 'asc' ? 'ascending' : 'descending') : 'none')
const sortIcon = (key) => (sortKey.value === key ? (sortDir.value === 'asc' ? 'arrow-up' : 'arrow-down') : 'sort')

// best marks the highest value in a column when the guides differ in it.
const best = computed(() => {
  const out = {}
  if (guides.value.length < 2) return out
  for (const key of ['people', 'places', 'summaries', 'coverage', 'confirmations', 'downloads']) {
    const values = guides.value.map((g) => g[key])
    const top = Math.max(...values)
    if (top > 0 && top > Math.min(...values)) out[key] = top
  }
  return out
})
const isBest = (g, key) => best.value[key] !== undefined && g[key] === best.value[key]
</script>

<template>
  <div class="wrap page">
    <a class="back" href="/search"><Icon name="chevron-left" :size="14" />Browse</a>

    <header class="bhead">
      <CoverTile :title="data.book.title" large />
      <div class="bhead-id">
        <h1>{{ data.book.title }}</h1>
        <p class="byline">
          <template v-for="(part, i) in byline(data.book)" :key="i"><span v-if="i" class="sep">·</span>{{ part }}</template>
        </p>
      </div>
      <dl class="ids">
        <dt>Book ID</dt>
        <dd class="chips"><CopyChip :value="data.book.id" label="book ID" /></dd>
        <template v-if="data.isbns?.length">
          <dt>{{ plural(data.isbns.length, 'ISBN', 'ISBNs') }}</dt>
          <dd class="chips"><CopyChip v-for="isbn in data.isbns" :key="isbn" :value="isbn" label="ISBN" /></dd>
        </template>
      </dl>
    </header>

    <p class="note">
      <Icon name="info" />
      <span>Guides are grouped by the text of the book they were made from, so every guide here fits the same text. BookOrbit still checks a guide against your own copy when you import it.</span>
    </p>

    <section class="panel" aria-labelledby="guides">
      <div class="tb">
        <h2 id="guides" class="tb-title">{{ count(data.book.guides) }} {{ plural(data.book.guides, 'guide', 'guides') }}</h2>
        <span v-if="data.maxPerBook" class="tb-meta">Up to {{ count(data.maxPerBook) }} per book</span>
        <span class="tb-spacer"></span>
        <span v-if="Object.keys(best).length" class="legend"><span class="best">Bold green</span> marks the highest value in a column</span>
      </div>

      <table class="tbl stack grid3 cmp">
        <thead>
          <tr>
            <th scope="col" class="c-pub">Publisher</th>
            <th scope="col" class="c-models">Built with</th>
            <th
              v-for="column in columns"
              :key="column.key"
              scope="col"
              :class="{ num: !['coverage', 'built'].includes(column.key) }"
              :aria-sort="guides.length > 1 ? ariaSort(column.key) : undefined"
            >
              <button v-if="guides.length > 1" type="button" class="th-sort" :title="column.title" @click="sortBy(column.key)">
                {{ column.label }}<Icon :name="sortIcon(column.key)" :size="12" />
              </button>
              <span v-else :title="column.title">{{ column.label }}</span>
            </th>
            <th scope="col" class="c-go"><span class="visually-hidden">Open</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="guide in sorted" :key="guide.id" class="rowlink" @click="openRow($event, `/guides/${guide.id}`)">
            <td class="c-pub full">
              <span class="pub">
                <Avatar :login="guide.publisher" :src="guide.avatar" small />
                <a class="title" :href="`/guides/${guide.id}`" :aria-label="`Guide by @${guide.publisher}`">@{{ guide.publisher }}</a>
              </span>
            </td>
            <td class="c-models full"><ModelList :models="guide.models" /></td>
            <td class="num" data-label="People"><span class="mono" :class="{ best: isBest(guide, 'people') }">{{ count(guide.people) }}</span></td>
            <td class="num" data-label="Places"><span class="mono" :class="{ best: isBest(guide, 'places') }">{{ count(guide.places) }}</span></td>
            <td class="num" data-label="Chapter summaries"><span class="mono" :class="{ best: isBest(guide, 'summaries') }">{{ count(guide.summaries) }}</span></td>
            <td data-label="Coverage"><CoverageMeter :coverage="guide.coverage" :best="isBest(guide, 'coverage')" /></td>
            <td class="c-date" data-label="Built">{{ guide.builtOn }}</td>
            <td class="num" data-label="Confirmed"><span class="mono" :class="{ best: isBest(guide, 'confirmations') }">{{ count(guide.confirmations) }}</span></td>
            <td class="num" data-label="Downloads"><span class="mono" :class="{ best: isBest(guide, 'downloads') }">{{ count(guide.downloads) }}</span></td>
            <td class="c-go"><span class="go"><Icon name="chevron-right" :size="14" /></span></td>
          </tr>
        </tbody>
      </table>
    </section>
  </div>
</template>
