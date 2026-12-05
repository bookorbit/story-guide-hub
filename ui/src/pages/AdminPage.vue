<script setup>
import { computed, inject } from 'vue'
import CoverTile from '../components/CoverTile.vue'
import EmptyState from '../components/EmptyState.vue'
import Icon from '../components/Icon.vue'
import { count, openRow, states } from '../format.js'

const props = defineProps({ data: { type: Object, required: true } })
const page = inject('page')

const totals = computed(() => {
  const c = props.data.counts
  return [
    { label: 'People', value: count(c.people) },
    { label: 'Public', value: count(c.public) },
    { label: 'Held', value: count(c.held) },
    { label: 'Hidden', value: count(c.hidden) },
    { label: 'Banned', value: count(c.banned) },
    { label: 'Stored', value: c.stored },
  ]
})

const link = (guide) => `/guides/${guide.id}${['removed', 'replaced'].includes(guide.status) ? '?review=1' : ''}`
const reports = (guide) => (guide.reports ?? []).reduce((n, r) => n + r.count, 0)
</script>

<template>
  <div class="wrap page">
    <header class="page-head">
      <div>
        <h1>Admin</h1>
        <p>Open a guide to make it public, hide it, delete it or ban its publisher.</p>
      </div>
    </header>

    <dl class="stat-row">
      <div v-for="item in totals" :key="item.label">
        <dt class="slabel">{{ item.label }}</dt>
        <dd class="sval">{{ item.value }}</dd>
      </div>
    </dl>

    <div class="stack-gap">
      <section class="panel" aria-labelledby="waiting">
        <div class="tb">
          <h2 id="waiting" class="tb-title">Needs a decision</h2>
          <span class="count-chip">{{ count(data.waiting.length) }}</span>
        </div>
        <table v-if="data.waiting.length" class="tbl stack grid3">
          <thead>
            <tr>
              <th scope="col" class="c-book">Guide</th>
              <th scope="col">Status</th>
              <th scope="col">Publisher</th>
              <th scope="col">Published</th>
              <th scope="col" class="num">Reports</th>
              <th scope="col" class="c-go"><span class="visually-hidden">Open</span></th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="guide in data.waiting" :key="guide.id" class="rowlink" @click="openRow($event, link(guide))">
              <td class="c-book full">
                <div class="bookcell">
                  <CoverTile :title="guide.title" />
                  <div>
                    <a class="title" :href="link(guide)">{{ guide.title }}</a>
                    <p v-if="guide.why" class="meta">Because {{ guide.why }}.</p>
                    <p v-for="report in guide.reports" :key="report.label" class="meta">Reported: {{ report.label }} ({{ count(report.count) }})</p>
                  </div>
                </div>
              </td>
              <td data-label="Status">
                <span v-if="states[guide.status]" class="badge" :class="`badge-${states[guide.status].tone}`">{{ states[guide.status].label }}</span>
              </td>
              <td data-label="Publisher"><span class="mono small">@{{ guide.publisher }}</span></td>
              <td class="c-date" data-label="Published"><span class="small">{{ guide.publishedOn }}</span></td>
              <td class="num" data-label="Reports"><span class="mono">{{ count(reports(guide)) }}</span></td>
              <td class="c-go num"><span class="go"><Icon name="chevron-right" :size="14" /></span></td>
            </tr>
          </tbody>
        </table>
        <EmptyState v-else icon="check-circle" title="Nothing is waiting." />
      </section>
      <p v-if="data.more" class="admin-note">Only part of the queue is shown. The rest appears as these are settled.</p>

      <section v-if="data.banned.length" class="panel" aria-labelledby="banned">
        <div class="tb">
          <h2 id="banned" class="tb-title">Banned accounts</h2>
          <span class="count-chip">{{ count(data.banned.length) }}</span>
        </div>
        <ul>
          <li v-for="account in data.banned" :key="account.account" class="acct-row">
            <div>
              <span class="mono">@{{ account.login }}</span>
              <p v-if="account.reason">{{ account.reason }}</p>
            </div>
            <form method="post" action="/admin/unban">
              <input type="hidden" name="csrf" :value="page.csrf">
              <input type="hidden" name="account" :value="account.account">
              <button type="submit" class="btn btn-sm">Unban</button>
            </form>
          </li>
        </ul>
      </section>
    </div>

    <p class="admin-note">Address bans, age exemptions and backups are done on the server with <code>guidehub admin</code>.</p>
  </div>
</template>
