<script setup>
import { computed } from 'vue'

// A GitHub picture when there is one, else the first letter of the login on a tone of its own.
const props = defineProps({
  login: { type: String, required: true },
  src: { type: String, default: '' },
  small: { type: Boolean, default: false },
})

const tone = computed(() => [...props.login].reduce((sum, c) => (sum * 31 + c.codePointAt(0)) % 9973, 7) % 6)
const px = computed(() => (props.small ? 22 : 26))
</script>

<template>
  <img
    v-if="src"
    class="av"
    :class="{ sm: small }"
    :src="`${src}&s=${px * 2}`"
    alt=""
    :width="px"
    :height="px"
    referrerpolicy="no-referrer"
    loading="lazy"
  >
  <span v-else class="av" :class="[`t${tone}`, { sm: small }]" aria-hidden="true">{{ [...login][0]?.toUpperCase() }}</span>
</template>
