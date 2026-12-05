<script setup>
import { computed } from 'vue'

const props = defineProps({
  coverage: { type: Number, required: true },
  best: { type: Boolean, default: false },
})

const clamped = computed(() => Math.max(0, Math.min(100, Math.round(props.coverage))))
</script>

<template>
  <span class="cov">
    <meter min="0" max="100" :value="clamped" aria-hidden="true"></meter>
    <span class="mono" :class="{ best }">{{ clamped }}%</span><span class="m-label"> coverage</span>
  </span>
</template>
