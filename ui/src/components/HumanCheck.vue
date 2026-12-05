<script setup>
import { inject, onMounted, ref } from 'vue'
import Icon from './Icon.vue'
import { captchaMissing, drawCaptcha } from '../captcha.js'

const page = inject('page')
const box = ref(null)

onMounted(() => drawCaptcha(box.value, page.siteKey, page.captcha))
</script>

<template>
  <div class="captcha">
    <div ref="box" class="captcha-box"></div>
    <p v-if="captchaMissing" class="captcha-message" role="alert"><Icon name="alert" />Complete the human check first.</p>
  </div>
</template>
