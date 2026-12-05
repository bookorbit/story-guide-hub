<script setup>
import Icon from './Icon.vue'
import { copyText } from '../toast.js'

defineProps({
  value: { type: String, required: true },
  label: { type: String, required: true },
})
</script>

<template>
  <button type="button" class="chip" :aria-label="`Copy ${label} ${value}`" :title="`Copy ${label}`" @click="copyText(value, label)">
    {{ value }}<Icon name="copy" :size="13" />
  </button>
</template>
