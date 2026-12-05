<script setup>
import HumanCheck from '../components/HumanCheck.vue'
import Icon from '../components/Icon.vue'
import { withCaptcha } from '../captcha.js'

defineProps({ data: { type: Object, required: true } })
</script>

<template>
  <div class="wrap center">
    <section class="card solo" aria-labelledby="signin">
      <span class="solo-ico neutral"><Icon name="github" :size="22" /></span>
      <h1 id="signin">Sign in</h1>
      <p>The hub uses your GitHub account to know who published what. It asks GitHub for nothing but your public name and picture, and revokes the token immediately after reading them.</p>

      <form method="post" action="/auth/github" @submit="withCaptcha">
        <input type="hidden" name="return" :value="data.return">
        <input type="hidden" name="cf-turnstile-response" value="">
        <HumanCheck />
        <button type="submit" class="btn btn-primary btn-lg btn-block"><Icon name="github" />Continue with GitHub</button>
      </form>

      <p class="small">Your account must be at least {{ data.minAgeDays }} days old, which keeps throwaway spam accounts out. Browsing and downloading need no account.</p>
    </section>
  </div>
</template>
