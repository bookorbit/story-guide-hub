<script setup>
import { computed } from 'vue'

// Guide files carry no cover art, so each book gets a small tile with its initials, in a tone
// picked from its title so the same book always looks the same.
const props = defineProps({
  title: { type: String, required: true },
  large: { type: Boolean, default: false },
})

const tone = computed(() => [...props.title].reduce((sum, c) => (sum * 31 + c.codePointAt(0)) % 9973, 7) % 6)

const initials = computed(() => {
  const words = props.title
    .split(/\s+/)
    .filter((w) => !/^(a|an|the|of|and|in|on|at|to|for|by|with|from|into|el|la|los|las|de|del|y|le|les|un|une)$/i.test(w))
  return (words.length ? words : [props.title]).slice(0, 2).map((w) => [...w][0] ?? '').join('').toUpperCase()
})
</script>

<template>
  <span class="tile" :class="[`t${tone}`, { lg: large }]" aria-hidden="true">{{ initials }}</span>
</template>
