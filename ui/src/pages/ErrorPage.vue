<script setup>
import { inject } from 'vue'
import Icon from '../components/Icon.vue'

const page = inject('page')
</script>

<template>
  <div class="wrap center">
    <section class="card solo" aria-labelledby="problem">
      <span class="solo-ico bad"><Icon name="alert" :size="22" /></span>
      <p v-if="page.status" class="status-code">Error {{ page.status }}</p>
      <h1 id="problem">{{ page.status ? page.title : 'Something went wrong' }}</h1>
      <p role="alert">{{ page.message }}</p>
      <div class="row">
        <a class="btn btn-primary" href="/"><Icon name="chevron-left" :size="14" />Back to the start</a>
        <a class="btn" href="/search">Browse guides</a>
      </div>
    </section>
  </div>
</template>
