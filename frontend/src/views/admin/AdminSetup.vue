<script setup>
// First-run setup: SETUP_KEY → admin username and password → optional authenticator → done.
import { ref, computed, onMounted } from 'vue'
import { api } from '../../lib/api.js'
import TotpSecret from '../../components/TotpSecret.vue'

const emit = defineEmits(['done'])

const state = ref(null) // GET /api/setup
const step = ref('key') // key | account | totp
const key = ref('')
const username = ref('admin')
const password = ref('')
const password2 = ref('')
const totp = ref(null) // { secret, link }
const code = ref('')
const error = ref('')
const busy = ref(false)

const passwordMin = computed(() => state.value?.password_min || 12)
const accountProblem = computed(() => {
  if (!username.value.trim()) return 'Choose a username.'
  if ([...password.value].length < passwordMin.value) return `The password needs at least ${passwordMin.value} characters.`
  if (password.value !== password2.value) return 'The two passwords don’t match.'
  return ''
})

onMounted(async () => {
  try {
    state.value = (await api.get('/api/setup')).data
  } catch (e) {
    error.value = e.message
  }
})

async function run(fn) {
  busy.value = true
  error.value = ''
  try {
    await fn()
  } catch (e) {
    error.value = e.message
    if (e.code === 'bad_key' || e.code === 'no_setup_key') step.value = 'key'
    if (e.code === 'already_set_up') emit('done')
  } finally {
    busy.value = false
  }
}

const checkKey = () => run(async () => {
  await api.post('/api/setup/check', { key: key.value.trim() })
  step.value = 'account'
})

function toAuthenticator() {
  if (accountProblem.value) {
    error.value = accountProblem.value
    return
  }
  run(async () => {
    totp.value = (await api.post('/api/setup/totp', { key: key.value.trim(), username: username.value.trim() })).data
    code.value = ''
    step.value = 'totp'
  })
}

function finish(withTotp) {
  if (!withTotp && accountProblem.value) {
    error.value = accountProblem.value
    return
  }
  run(async () => {
    await api.post('/api/setup', {
      key: key.value.trim(), username: username.value.trim(), password: password.value,
      totp_secret: withTotp ? totp.value.secret : '', code: withTotp ? code.value.trim() : '',
    })
    password.value = password2.value = ''
    emit('done')
  })
}
</script>

<template>
  <div class="card shadow-sm mx-auto mt-4" style="max-width: 30rem">
    <div class="card-body">
      <h1 class="h5 mb-1"><i class="bi bi-stars"></i> Set up quick-share</h1>
      <p class="small text-body-secondary mb-3">There is no admin account yet. Create it here.</p>

      <div v-if="state?.reset_on" class="alert alert-warning small py-2">
        <code>ADMIN_RESET</code> is on, so the admin account is removed at every start. Remove it from
        <code>docker-compose.yml</code> after this setup and restart the container.
      </div>

      <div v-if="!state" class="text-center py-3"><div class="spinner-border spinner-border-sm"></div></div>

      <div v-else-if="!state.key_set" class="alert alert-info small mb-0">
        Setup is locked. Put a long random string in <code>SETUP_KEY</code> in <code>docker-compose.yml</code>
        (at least 16 characters), run <code>docker compose up -d</code>, then come back and enter it here.
      </div>

      <form v-else-if="step === 'key'" @submit.prevent="checkKey">
        <label class="form-label small" for="setup-key">Setup key (<code>SETUP_KEY</code> from <code>docker-compose.yml</code>)</label>
        <input id="setup-key" v-model="key" type="password" class="form-control mb-2" autocomplete="off" autofocus />
        <div v-if="error" class="small text-danger mb-2">{{ error }}</div>
        <button type="submit" class="btn btn-primary w-100" :disabled="busy || !key.trim()">
          <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Continue
        </button>
      </form>

      <form v-else-if="step === 'account'" @submit.prevent="toAuthenticator">
        <label class="form-label small" for="setup-user">Admin username</label>
        <input id="setup-user" v-model="username" class="form-control mb-2" autocomplete="username" maxlength="40" />
        <label class="form-label small" for="setup-pass">Password (at least {{ passwordMin }} characters)</label>
        <input id="setup-pass" v-model="password" type="password" class="form-control mb-2" autocomplete="new-password" />
        <label class="form-label small" for="setup-pass2">Password again</label>
        <input id="setup-pass2" v-model="password2" type="password" class="form-control mb-3" autocomplete="new-password" />
        <div v-if="error" class="small text-danger mb-2">{{ error }}</div>
        <button type="submit" class="btn btn-primary w-100 mb-2" :disabled="busy">
          <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Next: authenticator app (recommended)
        </button>
        <button type="button" class="btn btn-outline-secondary w-100" :disabled="busy" @click="finish(false)">
          Finish without an authenticator
        </button>
      </form>

      <form v-else @submit.prevent="finish(true)">
        <p class="small mb-2">With an authenticator, logging in needs a code from your phone as well as the password.</p>
        <TotpSecret v-model:code="code" :secret="totp.secret" :link="totp.link" class="mb-3" />
        <div v-if="error" class="small text-danger mb-2">{{ error }}</div>
        <button type="submit" class="btn btn-primary w-100 mb-2" :disabled="busy || code.trim().length < 6">
          <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Finish setup
        </button>
        <div class="d-flex justify-content-between">
          <button type="button" class="btn btn-link btn-sm px-0" :disabled="busy" @click="step = 'account'; error = ''">Back</button>
          <button type="button" class="btn btn-link btn-sm px-0" :disabled="busy" @click="finish(false)">Skip the authenticator</button>
        </div>
      </form>
    </div>
  </div>
</template>
