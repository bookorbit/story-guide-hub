<script setup>
import CoverTile from './CoverTile.vue'
import CoverageMeter from './CoverageMeter.vue'
import ModelList from './ModelList.vue'
import { byline, count, openRow, plural } from '../format.js'

defineProps({
  books: { type: Array, required: true },
  mode: { type: String, default: 'table' },
})
</script>

<template>
  <ul v-if="mode === 'cards'" class="cards">
    <li v-for="book in books" :key="book.id" class="bcard rowlink" @click="openRow($event, `/books/${book.id}`)">
      <div class="bookcell">
        <CoverTile :title="book.title" />
        <div>
          <a class="title" :href="`/books/${book.id}`">{{ book.title }}</a>
          <p class="meta">
            <template v-for="(part, i) in byline(book)" :key="i"><span v-if="i" class="sep">·</span>{{ part }}</template>
          </p>
        </div>
      </div>
      <ModelList :models="book.models" inline />
      <div class="bcard-foot">
        <CoverageMeter :coverage="book.coverage" />
        <span><span class="mono" :class="book.confirmations > 0 ? 'pos' : 'zero'">{{ count(book.confirmations) }}</span> confirmed</span>
        <span><span class="mono">{{ count(book.guides) }}</span> {{ plural(book.guides, 'guide', 'guides') }}</span>
      </div>
    </li>
  </ul>

  <table v-else class="tbl stack books">
    <thead>
      <tr>
        <th scope="col" class="c-book">Book</th>
        <th scope="col" class="c-models">Built with</th>
        <th scope="col" class="c-cov">Coverage</th>
        <th scope="col" class="num">Confirmed</th>
        <th scope="col" class="num">Guides</th>
      </tr>
    </thead>
    <tbody>
      <tr v-for="book in books" :key="book.id" class="rowlink" @click="openRow($event, `/books/${book.id}`)">
        <td class="c-book">
          <div class="bookcell">
            <CoverTile :title="book.title" />
            <div>
              <a class="title" :href="`/books/${book.id}`">{{ book.title }}</a>
              <p class="meta">
                <template v-for="(part, i) in byline(book)" :key="i"><span v-if="i" class="sep">·</span>{{ part }}</template>
              </p>
            </div>
          </div>
        </td>
        <td class="c-models"><ModelList :models="book.models" /></td>
        <td class="c-cov"><CoverageMeter :coverage="book.coverage" /></td>
        <td class="num">
          <span class="mono" :class="book.confirmations > 0 ? 'pos' : 'zero'">{{ count(book.confirmations) }}</span><span class="m-label"> confirmed</span>
        </td>
        <td class="num">
          <span class="mono">{{ count(book.guides) }}</span><span class="m-label">{{ ` ${plural(book.guides, 'guide', 'guides')}` }}</span>
        </td>
      </tr>
    </tbody>
  </table>
</template>
