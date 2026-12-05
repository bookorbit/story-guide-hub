<script setup>
import { provide, ref } from 'vue'
import Icon from './components/Icon.vue'
import SiteHeader from './components/SiteHeader.vue'
import SiteFooter from './components/SiteFooter.vue'
import Toast from './components/Toast.vue'
import HomePage from './pages/HomePage.vue'
import SearchPage from './pages/SearchPage.vue'
import CommunityPage from './pages/CommunityPage.vue'
import BookPage from './pages/BookPage.vue'
import GuidePage from './pages/GuidePage.vue'
import UploadPage from './pages/UploadPage.vue'
import UploadedPage from './pages/UploadedPage.vue'
import MinePage from './pages/MinePage.vue'
import AboutPage from './pages/AboutPage.vue'
import SigninPage from './pages/SigninPage.vue'
import ErrorPage from './pages/ErrorPage.vue'
import AdminPage from './pages/AdminPage.vue'
import BookOrbitConnectPage from './pages/BookOrbitConnectPage.vue'
import BookOrbitFrame from './pages/BookOrbitFrame.vue'

const props = defineProps({ page: { type: Object, required: true } })
provide('page', props.page)

const notice = ref(props.page.notice ?? '')

const pages = {
  home: HomePage,
  search: SearchPage,
  community: CommunityPage,
  book: BookPage,
  guide: GuidePage,
  upload: UploadPage,
  uploaded: UploadedPage,
  mine: MinePage,
  about: AboutPage,
  signin: SigninPage,
  admin: AdminPage,
  'bookorbit-connect': BookOrbitConnectPage,
  error: ErrorPage,
}
</script>

<template>
  <BookOrbitFrame v-if="page.page === 'bookorbit-frame'" />
  <template v-else>
    <a class="skip" href="#main">Skip to content</a>
    <div class="layout">
      <SiteHeader />
      <div v-if="notice" class="notice-bar">
        <div class="wrap notice" role="status">
          <Icon name="check-circle" />
          <span>{{ notice }}</span>
          <button type="button" class="icon-btn sm" aria-label="Dismiss" @click="notice = ''"><Icon name="x" :size="15" /></button>
        </div>
      </div>
      <main id="main">
        <component :is="pages[page.page] ?? ErrorPage" :data="page.data ?? {}" />
      </main>
      <SiteFooter />
      <Toast />
    </div>
  </template>
</template>
