<script setup>
import { computed, inject, nextTick, onMounted, ref } from 'vue'
import Avatar from '../components/Avatar.vue'
import CopyChip from '../components/CopyChip.vue'
import CoverTile from '../components/CoverTile.vue'
import HumanCheck from '../components/HumanCheck.vue'
import Icon from '../components/Icon.vue'
import ModerationCard from '../components/ModerationCard.vue'
import ModelList from '../components/ModelList.vue'
import { withCaptcha } from '../captcha.js'
import { byline, count, languageName, plural, signInLink, states } from '../format.js'

const props = defineProps({ data: { type: Object, required: true } })
const page = inject('page')
const guide = props.data.guide
const active = guide.status === 'active'
const live = active || guide.status === 'held' || guide.status === 'hidden'
const canDownload = active || (live && !!props.data.admin)
const removing = ref(false)
const reporting = ref(false)

const back = computed(() => {
  if (active) return { href: `/books/${guide.bookId}`, label: 'All guides for this book' }
  if (props.data.own) return { href: '/me', label: 'Your guides' }
  return { href: '/admin', label: 'Admin' }
})

const holds = [
  { label: 'Relationships', value: guide.relationships },
  { label: 'People', value: guide.people },
  { label: 'Terms', value: guide.terms },
  { label: 'Places', value: guide.places },
  { label: 'Chapter summaries', value: guide.summaries },
  { label: 'Groups', value: guide.groups },
]

// The tabs keep their place in the address, so a reload or a shared link opens the same one.
const tabs = [
  { key: 'overview', label: 'Overview' },
  { key: 'details', label: 'File details' },
]
const fromHash = () => {
  const key = window.location.hash.slice(1)
  return tabs.some((t) => t.key === key) ? key : 'overview'
}
const tab = ref(fromHash())
const tabButtons = ref([])

const select = (key, focus = false) => {
  tab.value = key
  const url = new URL(window.location.href)
  url.hash = key === 'overview' ? '' : key
  window.history.replaceState(window.history.state, '', url.pathname + url.search + url.hash)
  if (focus) nextTick(() => tabButtons.value[tabs.findIndex((t) => t.key === key)]?.focus())
}

const onTabKey = (event) => {
  const i = tabs.findIndex((t) => t.key === tab.value)
  const moves = { ArrowRight: i + 1, ArrowLeft: i - 1, Home: 0, End: tabs.length - 1 }
  if (!(event.key in moves)) return
  event.preventDefault()
  select(tabs[(moves[event.key] + tabs.length) % tabs.length].key, true)
}

onMounted(() => {
  // Only a tab's own name in the address picks a tab; the skip link and other anchors leave it be.
  window.addEventListener('hashchange', () => {
    const key = window.location.hash.slice(1)
    if (!key || tabs.some((t) => t.key === key)) tab.value = fromHash()
  })
})
</script>

<template>
  <div class="wrap page">
    <div class="ggrid">
      <div class="g-top">
        <a class="back" :href="back.href"><Icon name="chevron-left" :size="14" />{{ back.label }}</a>
        <header class="ghead">
          <CoverTile :title="guide.title" large />
          <div>
            <h1>{{ guide.title }}</h1>
            <p class="byline">
              <template v-for="(part, i) in byline(guide)" :key="i"><span v-if="i" class="sep">·</span>{{ part }}</template>
            </p>
            <div class="gmeta">
              <span v-if="states[guide.status]" class="badge" :class="`badge-${states[guide.status].tone}`">{{ states[guide.status].label }}</span>
              <span class="gmeta-pub">
                Guide by
                <Avatar :login="guide.publisher" :src="guide.avatar" small />
                <a :href="`https://github.com/${guide.publisher}`" rel="noopener noreferrer nofollow ugc">@{{ guide.publisher }}</a>
              </span>
              <span>Published {{ guide.publishedOn }}</span>
            </div>
          </div>
        </header>

        <p v-if="data.own && guide.status === 'held'" class="banner banner-warn" role="status">
          <Icon name="clock" />
          <span>Only you and moderators can see this guide. It is waiting for a moderator because {{ guide.heldBecause }}.</span>
        </p>
        <p v-if="data.own && guide.status === 'hidden'" class="banner banner-bad" role="status">
          <Icon name="eye-off" />
          <span>Only you and moderators can see this guide. It is hidden until a moderator looks at it, because {{ guide.heldBecause }}.</span>
        </p>
      </div>

      <aside v-if="canDownload || data.own || data.admin" class="g-side" :class="{ sticky: !data.own && !data.admin }" aria-label="Get this guide">
        <section v-if="canDownload" class="card dl" aria-labelledby="get">
          <div class="dl-head">
            <h2 id="get">Download</h2>
            <span class="muted small">{{ guide.size }}</span>
          </div>
          <HumanCheck />
          <form method="post" :action="`/guides/${guide.id}/download`" @submit="withCaptcha">
            <input type="hidden" name="cf-turnstile-response" value="">
            <button type="submit" class="btn btn-primary btn-lg btn-block"><Icon name="download" />Download guide</button>
          </form>
          <p class="dl-hint">In BookOrbit, choose <strong>Story guides › Import</strong>. BookOrbit checks the guide against your copy before using it.</p>

          <div v-if="active && page.user && !data.own" class="dl-more">
            <form method="post" :action="`/guides/${guide.id}/confirm`" @submit="withCaptcha">
              <input type="hidden" name="csrf" :value="page.csrf">
              <input type="hidden" name="cf-turnstile-response" value="">
              <input type="hidden" name="on" :value="data.confirmed ? '0' : '1'">
              <button type="submit" class="btn btn-block" :class="{ 'btn-pressed': data.confirmed }" :aria-pressed="data.confirmed">
                <Icon name="check" />{{ data.confirmed ? 'Worked for you' : 'It worked for me' }}
              </button>
            </form>
            <p v-if="data.reported" class="fb-done"><Icon name="check-circle" />You reported this guide.</p>
            <template v-else>
              <button
                type="button"
                class="btn btn-ghost btn-sm btn-block"
                :aria-expanded="reporting"
                aria-controls="report-form"
                @click="reporting = !reporting"
              ><Icon name="flag" :size="14" />Report a problem</button>
              <form
                v-if="reporting"
                id="report-form"
                class="report"
                method="post"
                :action="`/guides/${guide.id}/report`"
                @submit="withCaptcha"
              >
                <input type="hidden" name="csrf" :value="page.csrf">
                <input type="hidden" name="cf-turnstile-response" value="">
                <fieldset>
                  <legend>What is wrong with it?</legend>
                  <div class="choices">
                    <label v-for="(reason, i) in data.reasons" :key="reason.code" class="choice">
                      <input type="radio" name="reason" :value="reason.code" :required="i === 0">
                      <span>{{ reason.label }}</span>
                    </label>
                  </div>
                </fieldset>
                <div class="row">
                  <button type="submit" class="btn btn-sm btn-danger">Send report</button>
                  <button type="button" class="btn btn-sm btn-ghost" @click="reporting = false">Cancel</button>
                </div>
              </form>
            </template>
          </div>
          <p v-else-if="active && !page.user" class="dl-more">
            <span><a class="link" :href="signInLink(`/guides/${guide.id}`)">Sign in with GitHub</a> to confirm this guide worked for you or report a problem.</span>
          </p>
        </section>

        <section v-if="data.own" class="card side-card" aria-labelledby="yours">
          <div class="card-head">
            <h2 id="yours">Your guide</h2>
            <span class="eyebrow">Publisher</span>
          </div>
          <p>An approved replacement takes the place of this guide.</p>
          <button v-if="!removing" type="button" class="btn btn-danger btn-block" @click="removing = true"><Icon name="trash" :size="15" />Remove this guide</button>
          <form v-else method="post" :action="`/guides/${guide.id}/remove`" class="confirm-box">
            <input type="hidden" name="csrf" :value="page.csrf">
            <p role="alert">Remove this guide from the hub? This cannot be undone.</p>
            <div class="row">
              <button type="submit" class="btn btn-sm btn-danger-solid">Yes, remove it</button>
              <button type="button" class="btn btn-sm" @click="removing = false">Keep it</button>
            </div>
          </form>
        </section>

        <ModerationCard v-if="data.admin" :guide="guide" :admin="data.admin" />
      </aside>

      <div class="g-body">
        <div class="tabs" role="tablist" aria-label="About this guide" @keydown="onTabKey">
          <button
            v-for="t in tabs"
            :id="`tab-${t.key}`"
            :key="t.key"
            ref="tabButtons"
            type="button"
            role="tab"
            class="tab"
            :aria-selected="tab === t.key"
            :aria-controls="`panel-${t.key}`"
            :tabindex="tab === t.key ? 0 : -1"
            @click="select(t.key)"
          >{{ t.label }}</button>
        </div>

        <div id="panel-overview" role="tabpanel" class="tabpanel" aria-labelledby="tab-overview" tabindex="0" :hidden="tab !== 'overview'">
          <div class="ov-top">
            <div>
              <p class="slabel">Story coverage</p>
              <div class="cov-big">
                <p class="sval">{{ guide.coverage }}%</p>
                <meter class="wide" min="0" max="100" :value="guide.coverage" aria-hidden="true"></meter>
              </div>
            </div>
            <div>
              <p class="slabel">Confirmed</p>
              <p class="sval" :class="{ pos: guide.confirmations > 0 }">{{ count(guide.confirmations) }}</p>
              <p class="ssub">{{ plural(guide.confirmations, 'reader says', 'readers say') }} it worked</p>
            </div>
            <div>
              <p class="slabel">Downloads</p>
              <p class="sval">{{ count(guide.downloads) }}</p>
              <p class="ssub">since {{ guide.publishedOn }}</p>
            </div>
          </div>
          <div class="sub-h">
            <h2>What the guide holds</h2>
            <span class="legend">Counts only, never guide content</span>
          </div>
          <dl class="sgrid">
            <div v-for="item in holds" :key="item.label">
              <dt class="slabel">{{ item.label }}</dt>
              <dd class="sval">{{ count(item.value) }}</dd>
            </div>
          </dl>
        </div>

        <div id="panel-details" role="tabpanel" class="tabpanel" aria-labelledby="tab-details" tabindex="0" :hidden="tab !== 'details'">
          <dl class="kv">
            <div class="kv-row"><dt>Built with</dt><dd><ModelList :models="guide.models" inline /></dd></div>
            <div class="kv-row"><dt>Built</dt><dd>{{ guide.builtOn }}</dd></div>
            <div class="kv-row"><dt>Language</dt><dd>{{ languageName(guide.language) }} <span class="mono muted">{{ guide.language.toUpperCase() }}</span></dd></div>
            <div class="kv-row"><dt>Chapters</dt><dd><span class="mono">{{ count(guide.chapters) }}</span></dd></div>
            <div class="kv-row"><dt>Words</dt><dd><span class="mono">{{ count(guide.words) }}</span></dd></div>
            <div class="kv-row"><dt>Builder version</dt><dd><span class="mono">{{ guide.pipeline || 'Not named' }}</span></dd></div>
            <div class="kv-row"><dt>File size</dt><dd>{{ guide.size }}</dd></div>
            <div class="kv-row">
              <dt>{{ plural(guide.isbns?.length ?? 0, 'ISBN', 'ISBNs') }}</dt>
              <dd>
                <span v-if="guide.isbns?.length" class="chips"><CopyChip v-for="isbn in guide.isbns" :key="isbn" :value="isbn" label="ISBN" /></span>
                <span v-else class="muted">None listed</span>
              </dd>
            </div>
            <div class="kv-row"><dt>Guide ID</dt><dd><CopyChip :value="guide.id" label="guide ID" /></dd></div>
          </dl>
        </div>

      </div>
    </div>
  </div>
</template>
