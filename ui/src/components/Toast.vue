<script setup>
import Icon from './Icon.vue'
import { toast } from '../toast.js'
</script>

<template>
  <div class="toast" :class="{ show: toast }" role="status" aria-live="polite">
    <template v-if="toast"><Icon name="check-circle" />{{ toast }}</template>
  </div>
</template>
