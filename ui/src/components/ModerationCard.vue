<script setup>
import { inject, ref } from 'vue'
import Icon from './Icon.vue'
import { count, plural, states } from '../format.js'

const props = defineProps({
  guide: { type: Object, required: true },
  admin: { type: Object, required: true },
})
const page = inject('page')
// asking is the action waiting for a second press: what cannot be undone takes two.
const asking = ref('')
const live = ['active', 'held', 'hidden'].includes(props.guide.status)
const action = (name) => `/admin/guides/${props.guide.id}/${name}`
</script>

<template>
  <section class="card side-card" aria-labelledby="moderation">
    <div class="card-head">
      <h2 id="moderation">Moderation</h2>
      <span class="eyebrow">Admin</span>
    </div>

    <div class="mod-status">
      <span v-if="states[guide.status]" class="badge" :class="`badge-${states[guide.status].tone}`">{{ states[guide.status].label }}</span>
      <p v-if="admin.why">Because {{ admin.why }}.</p>
    </div>

    <div class="mod-reports">
      <h3>Reports</h3>
      <ul v-if="admin.reports?.length">
        <li v-for="report in admin.reports" :key="report.label">
          <span>{{ report.label }}</span>
          <span class="count-chip" :aria-label="`${count(report.count)} ${plural(report.count, 'report', 'reports')}`">{{ count(report.count) }}</span>
        </li>
      </ul>
      <p v-else>No open reports.</p>
    </div>

    <div class="mod-actions">
      <form v-if="live && guide.status !== 'active'" method="post" :action="action('approve')">
        <input type="hidden" name="csrf" :value="page.csrf">
        <button type="submit" class="btn btn-block"><Icon name="check" />Make public</button>
      </form>
      <div v-if="admin.reports?.length || (live && guide.status !== 'hidden')" class="split">
        <form v-if="admin.reports?.length" method="post" :action="action('dismiss')">
          <input type="hidden" name="csrf" :value="page.csrf">
          <button type="submit" class="btn btn-sm btn-block">Dismiss reports</button>
        </form>
        <form v-if="live && guide.status !== 'hidden'" method="post" :action="action('hide')">
          <input type="hidden" name="csrf" :value="page.csrf">
          <button type="submit" class="btn btn-sm btn-block"><Icon name="eye-off" :size="14" />Hide</button>
        </form>
      </div>

      <template v-if="live">
        <button v-if="asking !== 'delete'" type="button" class="btn btn-danger btn-block" @click="asking = 'delete'">Delete for good</button>
        <form v-else method="post" :action="action('delete')" class="confirm-box">
          <input type="hidden" name="csrf" :value="page.csrf">
          <p role="alert">Delete this guide? Neither it nor a copy of it can be published again.</p>
          <div class="row">
            <button type="submit" class="btn btn-sm btn-danger-solid">Yes, delete it</button>
            <button type="button" class="btn btn-sm" @click="asking = ''">Cancel</button>
          </div>
        </form>
      </template>

      <p v-if="admin.publisherBanned" class="mod-banned"><Icon name="ban" />The publisher is banned.</p>
      <template v-else-if="!admin.publisherIsAdmin">
        <button v-if="asking !== 'ban'" type="button" class="btn btn-danger btn-block" @click="asking = 'ban'">Ban the publisher</button>
        <form v-else method="post" :action="action('ban')" class="confirm-box">
          <input type="hidden" name="csrf" :value="page.csrf">
          <p role="alert">Ban @{{ guide.publisher }}? The account is signed out and cannot sign in again.</p>
          <label class="choice"><input type="checkbox" name="purge" value="1"><span>Also delete all their guides for good</span></label>
          <div class="row">
            <button type="submit" class="btn btn-sm btn-danger-solid">Yes, ban</button>
            <button type="button" class="btn btn-sm" @click="asking = ''">Cancel</button>
          </div>
        </form>
      </template>
    </div>
  </section>
</template>
