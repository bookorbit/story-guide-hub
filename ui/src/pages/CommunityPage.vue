<script setup>
import { computed, ref } from 'vue'
import Icon from '../components/Icon.vue'
import { count } from '../format.js'

const props = defineProps({ data: { type: Object, required: true } })

const stats = computed(() => [
  { label: 'Books with guides', value: props.data.counts.books },
  { label: 'Public guides', value: props.data.counts.guides },
  { label: 'Contributors', value: props.data.publishers },
  { label: 'Downloads', value: props.data.downloads },
  { label: 'Reader confirmations', value: props.data.confirmations },
])

const metrics = [
  {
    key: 'confirmed', tab: 'Most confirmed', column: 'Confirmations',
    empty: 'No guides have been confirmed yet.',
    note: 'A confirmation means a reader selected “It worked for me.”',
  },
  {
    key: 'downloaded', tab: 'Most downloaded', column: 'Downloads',
    empty: 'No guides have been downloaded yet.',
    note: 'Download counts cover guide versions currently listed.',
  },
]

const selected = ref(metrics[0].key)

function moveTab(event) {
  const tabs = [...event.currentTarget.querySelectorAll('[role="tab"]')]
  const current = tabs.indexOf(event.target)
  let next
  switch (event.key) {
    case 'ArrowLeft': next = (current - 1 + tabs.length) % tabs.length; break
    case 'ArrowRight': next = (current + 1) % tabs.length; break
    case 'Home': next = 0; break
    case 'End': next = tabs.length - 1; break
    default: return
  }
  event.preventDefault()
  selected.value = metrics[next].key
  tabs[next].focus()
}
</script>

<template>
  <div class="community wrap">
    <div class="community-intro">
      <div>
        <h1>Community</h1>
        <p>Find guides readers have tried, and give a new guide its first confirmation.</p>
      </div>
      <a class="btn btn-primary" href="/upload"><Icon name="plus" :size="15" />Publish a guide</a>
    </div>

    <dl class="community-stats" aria-label="Public catalog totals">
      <div v-for="stat in stats" :key="stat.label" class="community-stat">
        <dt>{{ stat.label }}</dt>
        <dd class="mono">{{ count(stat.value) }}</dd>
      </div>
    </dl>

    <div class="community-grid">
      <section class="panel" aria-labelledby="leaderboard">
        <div class="community-panel-head">
          <h2 id="leaderboard">Guide leaderboard</h2>
          <div class="community-segment" role="tablist" aria-label="Rank guides by" @keydown="moveTab">
            <button
              v-for="metric in metrics"
              :id="`community-tab-${metric.key}`"
              :key="metric.key"
              :aria-controls="`community-${metric.key}`"
              :aria-selected="selected === metric.key"
              :tabindex="selected === metric.key ? 0 : -1"
              type="button"
              role="tab"
              @click="selected = metric.key"
            >{{ metric.tab }}</button>
          </div>
        </div>

        <div
          v-for="metric in metrics"
          :id="`community-${metric.key}`"
          :key="metric.key"
          :aria-labelledby="`community-tab-${metric.key}`"
          :hidden="selected !== metric.key"
          role="tabpanel"
        >
          <table v-if="data[metric.key]?.length" class="community-table" :aria-label="`Guides ranked by ${metric.column.toLowerCase()}`">
            <colgroup><col class="community-rank-col"><col><col class="community-count-col"></colgroup>
            <thead>
              <tr><th scope="col" aria-label="Rank">#</th><th scope="col">Guide</th><th scope="col">{{ metric.column }}</th></tr>
            </thead>
            <tbody>
              <tr v-for="guide in data[metric.key]" :key="guide.id">
                <td class="community-rank mono">{{ count(guide.rank) }}</td>
                <td>
                  <a class="community-guide-link" :href="`/guides/${guide.id}`">{{ guide.title }}</a>
                  <div v-if="guide.authors?.length" class="community-secondary">{{ guide.authors.join(', ') }}</div>
                </td>
                <td class="community-number mono">{{ count(guide.count) }}</td>
              </tr>
            </tbody>
          </table>
          <p v-else class="community-empty">{{ metric.empty }}</p>
          <p class="community-table-note">{{ metric.note }}</p>
        </div>
      </section>

      <section id="contributors" class="panel" aria-labelledby="contributors-heading">
        <div class="community-panel-head"><h2 id="contributors-heading">Contributors</h2></div>
        <table v-if="data.contributors?.length" class="community-table community-contributor-table" aria-label="Top contributors by public guides shared">
          <colgroup><col><col class="community-publisher-guides"><col class="community-publisher-confirms"></colgroup>
          <thead>
            <tr><th scope="col">Publisher</th><th scope="col" aria-label="Guides shared">Guides</th><th scope="col">Confirmations</th></tr>
          </thead>
          <tbody>
            <tr v-for="publisher in data.contributors" :key="publisher.login">
              <td>
                <div class="community-contributor-name">
                  <span class="community-initial" aria-hidden="true">{{ publisher.login.charAt(0).toUpperCase() }}</span>
                  <strong>@{{ publisher.login }}</strong>
                </div>
              </td>
              <td class="community-number mono">{{ count(publisher.guides) }}</td>
              <td class="community-number mono">{{ count(publisher.confirmations) }}</td>
            </tr>
          </tbody>
        </table>
        <p v-else class="community-empty">No contributors yet.</p>
      </section>
    </div>

    <section v-if="data.untested?.length" class="panel community-test" aria-labelledby="help-test">
      <div class="community-panel-head">
        <h2 id="help-test">Help test a guide</h2>
        <p class="community-secondary">These guides are waiting for their first confirmation.</p>
      </div>
      <ul class="community-test-grid">
        <li v-for="guide in data.untested" :key="guide.id">
          <a class="community-test-link" :href="`/guides/${guide.id}`">
            <span>
              <strong>{{ guide.title }}</strong>
              <span v-if="guide.authors?.length" class="community-secondary">{{ guide.authors.join(', ') }}</span>
            </span>
            <Icon name="chevron-right" :size="15" />
          </a>
        </li>
      </ul>
    </section>

    <div class="community-bottom">
      <p>Public catalog snapshot · {{ data.snapshot }}</p>
      <details class="community-counts-info">
        <summary>How counts work</summary>
        <p>The top 25 contributors are ordered by public guides shared. Guides with the same count share a leaderboard rank.</p>
      </details>
    </div>
  </div>
</template>
