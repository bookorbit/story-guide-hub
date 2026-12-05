<script setup>
import { computed } from 'vue'
import BookList from '../components/BookList.vue'
import CatalogFilters from '../components/CatalogFilters.vue'
import EmptyState from '../components/EmptyState.vue'
import Icon from '../components/Icon.vue'
import ViewSwitch from '../components/ViewSwitch.vue'
import { count, languageName, plural } from '../format.js'
import { catalogMode } from '../viewMode.js'

const props = defineProps({ data: { type: Object, required: true } })

const heading = computed(() => (props.data.query ? `Results for “${props.data.query}”` : 'Browse guides'))
const clearHref = computed(() => {
  const v = new URLSearchParams()
  if (props.data.lang) v.set('lang', props.data.lang)
  if (props.data.sort && props.data.sort !== 'relevance') v.set('sort', props.data.sort)
  const s = v.toString()
  return `/search${s ? `?${s}` : ''}`
})
</script>

<template>
  <div class="wrap pane">
    <CatalogFilters :languages="data.languages ?? []" :query="data.query" :lang="data.lang" :sort="data.sort" />

    <section class="panel" aria-labelledby="results">
      <div class="tb">
        <h1 id="results" class="tb-title">{{ heading }}</h1>
        <span class="tb-meta">
          {{ count(data.books?.length ?? 0) }} {{ plural(data.books?.length ?? 0, 'book', 'books') }}
          <template v-if="data.lang"> in {{ languageName(data.lang) }}</template>
          · page {{ count(data.page) }}
        </span>
        <a v-if="data.query" class="tb-link" :href="clearHref">Clear search</a>
        <span class="tb-spacer"></span>
        <ViewSwitch v-if="data.books?.length" />
      </div>

      <BookList v-if="data.books?.length" :books="data.books" :mode="catalogMode" />
      <EmptyState
        v-else-if="data.page > 1"
        icon="search"
        title="There are no more results."
      >
        <a v-if="data.prev" class="btn" :href="data.prev"><Icon name="chevron-left" :size="14" />Previous page</a>
      </EmptyState>
      <EmptyState
        v-else
        icon="search"
        :title="data.query ? `No guides found for “${data.query}”.` : 'No guides found.'"
        text="Try fewer words, or the author’s name."
      >
        <a class="btn" href="/search">Browse every guide</a>
      </EmptyState>

      <nav v-if="data.prev || data.next" class="pager" aria-label="Pages">
        <span class="tb-meta">Page {{ count(data.page) }}</span>
        <span class="pager-btns">
          <a v-if="data.prev" class="btn btn-sm" :href="data.prev" rel="prev"><Icon name="chevron-left" :size="14" />Previous</a>
          <span v-else class="btn btn-sm" aria-disabled="true"><Icon name="chevron-left" :size="14" />Previous</span>
          <a v-if="data.next" class="btn btn-sm" :href="data.next" rel="next">Next<Icon name="chevron-right" :size="14" /></a>
          <span v-else class="btn btn-sm" aria-disabled="true">Next<Icon name="chevron-right" :size="14" /></span>
        </span>
      </nav>
    </section>
  </div>
</template>
