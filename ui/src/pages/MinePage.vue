<script setup>
import { inject } from 'vue'
import CoverTile from '../components/CoverTile.vue'
import EmptyState from '../components/EmptyState.vue'
import Icon from '../components/Icon.vue'
import { count, openRow, states } from '../format.js'

defineProps({ data: { type: Object, required: true } })
const page = inject('page')
</script>

<template>
  <div class="wrap page">
    <header class="page-head">
      <div>
        <h1>Your guides</h1>
        <p>Signed in as <strong class="mono">@{{ page.user?.login }}</strong></p>
      </div>
      <div class="row">
        <a class="btn btn-primary" href="/upload"><Icon name="plus" :size="15" />Publish a guide</a>
        <form method="post" action="/auth/logout">
          <input type="hidden" name="csrf" :value="page.csrf">
          <button type="submit" class="btn"><Icon name="sign-out" :size="15" />Sign out</button>
        </form>
      </div>
    </header>

    <section class="panel" aria-labelledby="published">
      <div class="tb">
        <h2 id="published" class="tb-title">Published</h2>
        <span class="count-chip">{{ count(data.guides?.length ?? 0) }}</span>
      </div>

      <table v-if="data.guides?.length" class="tbl stack grid3 mine">
        <thead>
          <tr>
            <th scope="col" class="c-guide">Guide</th>
            <th scope="col" class="c-status">Status</th>
            <th scope="col">Published</th>
            <th scope="col" class="num">Confirmed</th>
            <th scope="col" class="num">Downloads</th>
            <th scope="col" class="c-go"><span class="visually-hidden">Open</span></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="guide in data.guides" :key="guide.id" class="rowlink" @click="openRow($event, `/guides/${guide.id}`)">
            <td class="c-guide full">
              <div class="bookcell">
                <CoverTile :title="guide.title" />
                <div>
                  <a class="title" :href="`/guides/${guide.id}`">{{ guide.title }}</a>
                  <p v-if="guide.authors?.length" class="meta">{{ guide.authors.join(', ') }}</p>
                </div>
              </div>
            </td>
            <td class="c-status full">
              <span v-if="states[guide.status]" class="badge" :class="`badge-${states[guide.status].tone}`">{{ states[guide.status].label }}</span>
              <span v-if="guide.heldBecause" class="because">Because {{ guide.heldBecause }}.</span>
            </td>
            <td class="c-date" data-label="Published"><span class="small">{{ guide.publishedOn }}</span></td>
            <td class="num" data-label="Confirmed"><span class="mono" :class="guide.confirmations > 0 ? 'pos' : 'zero'">{{ count(guide.confirmations) }}</span></td>
            <td class="num" data-label="Downloads"><span class="mono">{{ count(guide.downloads) }}</span></td>
            <td class="c-go num">
              <a class="tb-link" :href="`/guides/${guide.id}`" tabindex="-1" aria-hidden="true">{{ states[guide.status]?.action ?? 'Inspect' }}<Icon name="chevron-right" :size="14" /></a>
            </td>
          </tr>
        </tbody>
      </table>

      <EmptyState v-else title="You have not published a guide yet." text="Export a guide from BookOrbit and publish it here.">
        <a class="btn btn-primary" href="/upload"><Icon name="plus" :size="15" />Publish one</a>
      </EmptyState>
    </section>
  </div>
</template>
