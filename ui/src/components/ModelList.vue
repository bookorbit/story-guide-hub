<script setup>
defineProps({
  models: { type: Array, default: () => [] },
  inline: { type: Boolean, default: false },
})
</script>

<template>
  <ul v-if="models?.length" class="models" :class="{ inline }">
    <li v-for="model in models" :key="model.role">
      <span class="mname" :title="model.name">{{ model.name }}</span>
      <span class="role">{{ model.role }}</span>
    </li>
  </ul>
  <span v-else class="none">Models not named</span>
</template>
