<script setup>
import Icon from './Icon.vue'
import { catalogMode, setCatalogMode } from '../viewMode.js'
</script>

<template>
  <div class="seg" role="group" aria-label="Layout">
    <button type="button" :aria-pressed="catalogMode === 'table'" aria-label="Rows" title="Rows" @click="setCatalogMode('table')">
      <Icon name="rows" :size="15" />
    </button>
    <button type="button" :aria-pressed="catalogMode === 'cards'" aria-label="Cards" title="Cards" @click="setCatalogMode('cards')">
      <Icon name="grid" :size="15" />
    </button>
  </div>
</template>
