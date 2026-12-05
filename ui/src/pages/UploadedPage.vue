<script setup>
import { computed } from 'vue'
import Icon from '../components/Icon.vue'
import { plural } from '../format.js'
import { copyText } from '../toast.js'

const props = defineProps({ data: { type: Object, required: true } })

const guidePath = computed(() => `/guides/${props.data.guide.id}`)
const copyLink = () => copyText(new URL(guidePath.value, window.location.origin).href, 'guide link')

const result = computed(() => {
  if (props.data.refused) return { title: 'Not published', icon: 'alert', tone: 'bad' }
  if (props.data.outcome === 'unchanged') return { title: 'Already published', icon: 'info', tone: 'neutral' }
  if (props.data.outcome === 'held') return { title: 'Waiting for a moderator', icon: 'clock', tone: 'warn' }
  return { title: 'Published', icon: 'check-circle', tone: '' }
})
</script>

<template>
  <div class="wrap center">
    <section class="card solo wide" aria-labelledby="result">
      <span class="solo-ico" :class="result.tone"><Icon :name="result.icon" :size="22" /></span>
      <h1 id="result">{{ result.title }}</h1>

      <template v-if="data.refused">
        <p class="lead" role="alert">{{ data.message }}</p>
        <div class="row">
          <a v-if="data.existing" class="btn btn-primary" :href="data.existing">See the guide that is already here<Icon name="chevron-right" :size="14" /></a>
          <a class="btn" href="/upload">Publish another file</a>
        </div>
      </template>

      <template v-else>
        <p v-if="data.outcome === 'unchanged'" class="lead">You published this very guide before. Nothing changed.</p>
        <p v-else-if="data.outcome === 'held'" class="lead" role="status">
          Your guide was accepted, but only you can see it until a moderator looks at it, because {{ data.guide.heldBecause }}.
        </p>
        <p v-else class="lead" role="status">Your guide for <strong>{{ data.guide.title }}</strong> is public.</p>

        <ul v-if="data.replaced || data.fixesRemoved || data.dropped" class="dots">
          <li v-if="data.replaced">It replaced your earlier guide for this book.</li>
          <li v-if="data.fixesRemoved">
            {{ data.fixesRemoved }} {{ plural(data.fixesRemoved, 'fix', 'fixes') }} you made in BookOrbit
            {{ plural(data.fixesRemoved, 'was', 'were') }} left out.
          </li>
          <li v-if="data.dropped">
            {{ data.dropped }} {{ plural(data.dropped, 'entry', 'entries') }} that made no sense
            {{ plural(data.dropped, 'was', 'were') }} left out.
          </li>
        </ul>

        <div class="row">
          <button v-if="data.public" type="button" class="btn btn-primary" @click="copyLink"><Icon name="copy" />Copy link</button>
          <a class="btn" :href="guidePath">View the guide<Icon name="chevron-right" :size="14" /></a>
          <a class="btn" href="/upload">Publish another</a>
        </div>
      </template>
    </section>
  </div>
</template>
