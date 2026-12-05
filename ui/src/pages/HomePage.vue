<script setup>
import BookList from '../components/BookList.vue'
import CatalogFilters from '../components/CatalogFilters.vue'
import EmptyState from '../components/EmptyState.vue'
import Icon from '../components/Icon.vue'
import ViewSwitch from '../components/ViewSwitch.vue'
import { count, maxFileLabel } from '../format.js'
import { catalogMode } from '../viewMode.js'

defineProps({ data: { type: Object, required: true } })

const how = [
  { icon: 'layers', title: 'Grouped by the book’s text', text: 'Guides are grouped by the text of the book they were made from, so editions with different titles stay together.' },
  { icon: 'shield', title: 'A clean copy of every file', text: 'The hub checks every file and serves its own clean copy, never the raw upload. Personal fixes are left out.' },
  { icon: 'users', title: 'Confirmed by readers', text: 'Readers confirm which guides worked for them, so the count tells you what to try first.' },
]
</script>

<template>
  <section class="intro-band" aria-labelledby="intro-title">
    <div class="wrap intro">
      <div class="intro-text">
        <div class="intro-title">
          <h1 id="intro-title">Story guides for BookOrbit</h1>
          <ul class="pills" aria-label="Catalog size">
            <li><span class="mono">{{ count(data.counts.books) }}</span> books</li>
            <li><span class="mono">{{ count(data.counts.guides) }}</span> guides</li>
          </ul>
        </div>
        <p>Download a <code>.storyguide</code> file and import it into BookOrbit, which checks it against your own copy of the book.</p>
      </div>
      <div class="intro-cta">
        <a class="btn btn-primary" href="/upload" aria-describedby="publish-needs"><Icon name="plus" :size="15" />Publish a guide</a>
        <p id="publish-needs" class="caption">Needs a GitHub account at least {{ count(data.minAgeDays || 30) }} days old. Files up to {{ maxFileLabel }}.</p>
      </div>
    </div>
  </section>

  <div class="wrap pane">
    <CatalogFilters :languages="data.languages ?? []" home />

    <section class="panel" aria-labelledby="recent">
      <div class="tb">
        <h2 id="recent" class="tb-title">Recently published</h2>
        <span class="count-chip">{{ count(data.recent?.length ?? 0) }}</span>
        <a v-if="data.recent?.length" class="tb-link" href="/search">Browse all<Icon name="chevron-right" :size="14" /></a>
        <span class="tb-spacer"></span>
        <ViewSwitch v-if="data.recent?.length" />
      </div>
      <BookList v-if="data.recent?.length" :books="data.recent" :mode="catalogMode" />
      <EmptyState v-else title="No guides have been published yet." text="Guides built in BookOrbit appear here once readers publish them.">
        <a class="btn btn-primary" href="/upload">Publish the first guide</a>
      </EmptyState>
    </section>
  </div>

  <section class="wrap how" aria-labelledby="how-it-works">
    <div class="sec-head">
      <h2 id="how-it-works">How it works</h2>
      <a class="tb-link" href="/about">Rules and details<Icon name="chevron-right" :size="14" /></a>
    </div>
    <ol class="panel how-panel">
      <li v-for="item in how" :key="item.icon">
        <span class="how-ico"><Icon :name="item.icon" /></span>
        <div>
          <h3>{{ item.title }}</h3>
          <p>{{ item.text }}</p>
        </div>
      </li>
    </ol>
  </section>
</template>
