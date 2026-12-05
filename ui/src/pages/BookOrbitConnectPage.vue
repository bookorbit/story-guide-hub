<script setup>
import { inject } from 'vue'

defineProps({ data: { type: Object, required: true } })
const page = inject('page')
function close() {
  window.close()
}
</script>

<template>
  <div class="wrap center">
    <section class="card solo" aria-labelledby="connect">
      <template v-if="data.connected">
        <h1 id="connect">BookOrbit connected</h1>
        <p>Return to the book in BookOrbit to publish the guide.</p>
        <button class="btn btn-primary" type="button" @click="close">Close window</button>
      </template>
      <template v-else>
        <h1 id="connect">Connect BookOrbit</h1>
        <p>Continue if BookOrbit shows this same code.</p>
        <p class="mono lead">{{ data.pair.slice(0, 6) }}</p>
        <p>This lets BookOrbit at <strong>{{ data.origin }}</strong> publish story guides as <strong>@{{ page.user.login }}</strong>.</p>
        <form method="post" action="/bookorbit/connect">
          <input type="hidden" name="csrf" :value="page.csrf">
          <input type="hidden" name="pair" :value="data.pair">
          <button class="btn btn-primary" type="submit">Connect BookOrbit</button>
        </form>
      </template>
    </section>
  </div>
</template>
