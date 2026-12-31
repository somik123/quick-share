<script setup>
import { ref, onMounted, watch } from 'vue'
import { useRouter } from 'vue-router'
import { api } from '../../lib/api.js'
import { adminExpired } from '../../lib/admin.js'
import { loadConfig } from '../../lib/config.js'
import AdminSetup from './AdminSetup.vue'

const router = useRouter()

const status = ref('checking') // checking | login | ready | setup
const username = ref('')
const password = ref('')
const code = ref('')
const needCode = ref(false)
const error = ref('')
const busy = ref(false)
const me = ref('')

const tabs = [
  { to: '/admin', label: 'Overview', icon: 'bi-speedometer2', exact: true },
  { to: '/admin/topics', label: 'Topics', icon: 'bi-collection' },
  { to: '/admin/files', label: 'Files', icon: 'bi-folder2' },
  { to: '/admin/blocks', label: 'Blocked IPs', icon: 'bi-slash-circle' },
  { to: '/admin/activity', label: 'Activity', icon: 'bi-activity' },
  { to: '/admin/logs', label: 'Logs', icon: 'bi-journal-text' },
  { to: '/admin/settings', label: 'Settings', icon: 'bi-sliders' },
  { to: '/admin/account', label: 'Account', icon: 'bi-person-gear' },
]

async function check() {
  try {
    const { data } = await api.get('/api/admin/me')
    me.value = data.username
    status.value = 'ready'
  } catch (e) {
    status.value = e.status === 404 ? 'setup' : 'login' // 404: no admin account yet
  }
}

// After setup the new admin is logged in; the Settings page is the next thing to look at.
async function setupDone() {
  await check()
  loadConfig()
  if (status.value === 'ready') router.push('/admin/settings')
}

async function login() {
  busy.value = true
  error.value = ''
  try {
    await api.post('/api/admin/login', { username: username.value, password: password.value, code: code.value })
    password.value = ''
    code.value = ''
    await check()
  } catch (e) {
    error.value = e.message
    if (e.code === 'bad_login') needCode.value = true // might be the code; show the field
  } finally {
    busy.value = false
  }
}

async function logout() {
  await api.post('/api/admin/logout').catch(() => {})
  status.value = 'login'
}

onMounted(check)
watch(adminExpired, () => (status.value = 'login'))
</script>

<template>
  <div v-if="status === 'checking'" class="text-center py-5"><div class="spinner-border"></div></div>

  <AdminSetup v-else-if="status === 'setup'" @done="setupDone" />

  <form v-else-if="status === 'login'" class="card shadow-sm mx-auto mt-4" style="max-width: 24rem" @submit.prevent="login">
    <div class="card-body">
      <h1 class="h5 mb-3"><i class="bi bi-shield-lock"></i> Admin login</h1>
      <input v-model="username" class="form-control mb-2" autocomplete="username" placeholder="Username" aria-label="Username" />
      <input v-model="password" type="password" class="form-control mb-2" autocomplete="current-password"
        placeholder="Password" aria-label="Password" />
      <input v-if="needCode" v-model="code" class="form-control mb-2" inputmode="numeric" autocomplete="one-time-code"
        placeholder="Authenticator code (if set up)" aria-label="Authenticator code" />
      <div v-if="error" class="small text-danger mb-2">{{ error }}</div>
      <button type="submit" class="btn btn-primary w-100" :disabled="busy">
        <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Log in
      </button>
      <button v-if="!needCode" type="button" class="btn btn-link btn-sm px-0 mt-2" @click="needCode = true">
        I use an authenticator code
      </button>
    </div>
  </form>

  <div v-else>
    <div class="d-flex flex-wrap align-items-center gap-2 mb-3">
      <ul class="nav nav-pills flex-wrap">
        <li v-for="t in tabs" :key="t.to" class="nav-item">
          <RouterLink :to="t.to" class="nav-link py-1 px-2" :exact-active-class="t.exact ? 'active' : ''"
            :active-class="t.exact ? '' : 'active'">
            <i class="bi" :class="t.icon"></i> {{ t.label }}
          </RouterLink>
        </li>
      </ul>
      <span class="flex-grow-1"></span>
      <span class="small text-body-secondary">{{ me }}</span>
      <button type="button" class="btn btn-sm btn-outline-secondary" @click="logout">
        <i class="bi bi-box-arrow-right"></i> Log out
      </button>
    </div>
    <RouterView />
  </div>
</template>
