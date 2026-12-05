<script setup>
import { computed, inject, onBeforeUnmount, onMounted, ref } from 'vue'
import Avatar from './Avatar.vue'
import Icon from './Icon.vue'
import { signInLink } from '../format.js'
import { theme, toggleTheme } from '../theme.js'

const page = inject('page')
const menuOpen = ref(false)
const navOpen = ref(false)
const account = ref(null)

const section = computed(() => {
  if (['search', 'book', 'guide'].includes(page.page)) return 'browse'
  if (['upload', 'uploaded'].includes(page.page)) return 'publish'
  if (page.page === 'community') return 'community'
  if (page.page === 'about') return 'about'
  return ''
})

const links = computed(() => [
  { href: '/search', label: 'Browse', key: 'browse' },
  { href: '/upload', label: 'Publish', key: 'publish' },
  { href: '/stats', label: 'Community', key: 'community' },
  { href: '/about', label: 'How it works', key: 'about' },
])

const currentQuery = computed(() => (page.page === 'search' ? page.data?.query ?? '' : ''))

const outside = (event) => {
  if (menuOpen.value && account.value && !account.value.contains(event.target)) menuOpen.value = false
}
const escape = (event) => {
  if (event.key === 'Escape' && menuOpen.value) {
    menuOpen.value = false
    account.value?.querySelector('.acct-btn')?.focus()
  }
}
onMounted(() => {
  document.addEventListener('click', outside)
  document.addEventListener('keydown', escape)
})
onBeforeUnmount(() => {
  document.removeEventListener('click', outside)
  document.removeEventListener('keydown', escape)
})
</script>

<template>
  <header class="appbar" :class="{ 'community-appbar': section === 'community' }">
    <div class="appbar-in">
      <div class="ab-left">
        <a class="brand" href="/" :aria-current="page.page === 'home' ? 'page' : undefined">
          <img class="brand-logo" src="/static/bookorbit-emerald-header.png" width="34" height="34" alt="">
          <span>BookOrbit Guides</span>
        </a>
        <nav class="ab-nav" aria-label="Main">
          <a
            v-for="link in links"
            :key="link.key"
            :href="link.href"
            :aria-current="section === link.key ? 'page' : undefined"
          >{{ link.label }}</a>
        </nav>
      </div>

      <form class="ab-search" action="/search" method="get" role="search">
        <label class="visually-hidden" for="header-query">Search guides by title, author, series or ISBN</label>
        <Icon name="search" />
        <input
          id="header-query"
          name="q"
          type="search"
          :value="currentQuery"
          :placeholder="section === 'community' ? 'Search title, author or ISBN' : 'Search title, author, series or ISBN'"
          maxlength="200"
          autocomplete="off"
          spellcheck="false"
        >
        <span class="kbd" aria-hidden="true">/</span>
      </form>

      <div class="ab-right">
        <button
          type="button"
          class="icon-btn"
          :aria-pressed="theme === 'dark'"
          aria-label="Dark theme"
          :title="theme === 'dark' ? 'Light theme (T)' : 'Dark theme (T)'"
          @click="toggleTheme"
        >
          <Icon :name="theme === 'dark' ? 'sun' : 'moon'" :size="17" />
        </button>

        <div v-if="page.user" ref="account" class="acct">
          <button
            type="button"
            class="acct-btn"
            :aria-expanded="menuOpen"
            aria-controls="account-menu"
            :aria-label="`Account: @${page.user.login}`"
            @click="menuOpen = !menuOpen"
          >
            <Avatar :login="page.user.login" :src="page.user.avatar" />
            <span class="acct-login">@{{ page.user.login }}</span>
            <Icon name="chevron-down" :size="14" />
          </button>
          <div v-if="menuOpen" id="account-menu" class="pop">
            <p class="pop-head">Signed in as <strong>@{{ page.user.login }}</strong></p>
            <a class="pop-item" href="/me"><Icon name="user" :size="15" />Your guides</a>
            <a v-if="page.user.admin" class="pop-item" href="/admin"><Icon name="admin" :size="15" />Admin</a>
            <form method="post" action="/auth/logout">
              <input type="hidden" name="csrf" :value="page.csrf">
              <button type="submit" class="pop-item"><Icon name="sign-out" :size="15" />Sign out</button>
            </form>
          </div>
        </div>
        <a v-else class="btn btn-sm" :href="signInLink(page.path)"><Icon name="sign-in" :size="15" />Sign in</a>

        <button
          type="button"
          class="icon-btn nav-toggle"
          :aria-expanded="navOpen"
          aria-controls="mobile-nav"
          aria-label="Menu"
          @click="navOpen = !navOpen"
        >
          <Icon :name="navOpen ? 'x' : 'menu'" :size="18" />
        </button>
      </div>
    </div>

    <nav v-if="navOpen" id="mobile-nav" class="mnav" aria-label="Menu">
      <a
        v-for="link in links"
        :key="link.key"
        :href="link.href"
        :aria-current="section === link.key ? 'page' : undefined"
      >{{ link.label }}</a>
      <a v-if="page.user" href="/me" :aria-current="page.page === 'mine' ? 'page' : undefined">Your guides</a>
      <a v-if="page.user?.admin" href="/admin" :aria-current="page.page === 'admin' ? 'page' : undefined">Admin</a>
    </nav>
  </header>
</template>
