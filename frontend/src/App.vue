<script setup>
import { computed } from 'vue'
import { config } from './lib/config.js'
import { themeChoice, cycleTheme } from './lib/theme.js'
import ToastNotice from './components/ToastNotice.vue'

const themeIcon = computed(() => ({ auto: 'bi-circle-half', light: 'bi-sun', dark: 'bi-moon-stars' })[themeChoice.value])
const themeLabel = computed(() => `Theme: ${themeChoice.value}`)
</script>

<template>
  <nav class="navbar border-bottom bg-body-tertiary">
    <div class="container-lg">
      <RouterLink class="navbar-brand d-flex align-items-center gap-2" to="/">
        <img src="/favicon.svg" alt="" width="26" height="26" />
        <span class="fw-semibold">quick-share</span>
      </RouterLink>
      <div class="d-flex align-items-center gap-1">
        <RouterLink v-if="config.admin_enabled" class="btn btn-sm btn-link text-body-secondary" to="/admin">
          <i class="bi bi-shield-lock"></i><span class="d-none d-sm-inline"> Admin</span>
        </RouterLink>
        <button type="button" class="btn btn-sm btn-link text-body-secondary" :title="themeLabel" :aria-label="themeLabel"
          @click="cycleTheme">
          <i class="bi" :class="themeIcon"></i>
        </button>
      </div>
    </div>
  </nav>
  <main class="container-lg py-3">
    <RouterView />
  </main>
  <ToastNotice />
</template>
