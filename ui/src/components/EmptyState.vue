<script setup>
import Icon from './Icon.vue'

defineProps({
  icon: { type: String, default: 'book' },
  title: { type: String, required: true },
  text: { type: String, default: '' },
})
</script>

<template>
  <div class="empty">
    <span class="empty-ico"><Icon :name="icon" :size="20" /></span>
    <h2>{{ title }}</h2>
    <p v-if="text">{{ text }}</p>
    <slot />
  </div>
</template>
