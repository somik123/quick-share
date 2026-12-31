<script setup>
// The admin's own login: change the password; turn the authenticator code on, replace it, or off.
import { ref, onMounted } from 'vue'
import { adminGet, adminSend } from '../../lib/admin.js'
import { showToast } from '../../lib/toast.js'
import TotpSecret from '../../components/TotpSecret.vue'

const me = ref(null) // { username, totp }
const pw = ref({ current: '', next: '', again: '' })
const pwError = ref('')
const totpNew = ref(null) // { secret, link } while setting one up
const totpCode = ref('')
const totpPassword = ref('')
const totpError = ref('')
const busy = ref(false)

async function load() {
  me.value = await adminGet('/api/admin/me').catch(() => null)
}
onMounted(load)

async function changePassword() {
  pwError.value = ''
  if ([...pw.value.next].length < 12) return (pwError.value = 'The new password needs at least 12 characters.')
  if (pw.value.next !== pw.value.again) return (pwError.value = 'The two new passwords don’t match.')
  busy.value = true
  try {
    await adminSend('PUT', '/api/admin/account/password', { current: pw.value.current, new: pw.value.next }, { quiet: true })
    pw.value = { current: '', next: '', again: '' }
    showToast('Password changed. Other admin sessions were logged out.')
  } catch (e) {
    pwError.value = e.message
  } finally {
    busy.value = false
  }
}

async function startTotp() {
  totpError.value = ''
  totpCode.value = ''
  totpNew.value = await adminSend('POST', '/api/admin/account/totp/new').catch(() => null)
}

async function saveTotp(secret) {
  totpError.value = ''
  busy.value = true
  try {
    await adminSend('PUT', '/api/admin/account/totp', { password: totpPassword.value, secret, code: totpCode.value.trim() }, { quiet: true })
    showToast(secret ? 'Authenticator code turned on.' : 'Authenticator code turned off.')
    totpNew.value = null
    totpPassword.value = ''
    await load()
  } catch (e) {
    totpError.value = e.message
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div v-if="me" class="row g-3">
    <div class="col-lg-6">
      <form class="card h-100" @submit.prevent="changePassword">
        <div class="card-body">
          <h2 class="h6"><i class="bi bi-key"></i> Password</h2>
          <p class="small text-body-secondary">Logged in as <strong>{{ me.username }}</strong>.</p>
          <input v-model="pw.current" type="password" class="form-control form-control-sm mb-2" autocomplete="current-password"
            placeholder="Current password" aria-label="Current password" />
          <input v-model="pw.next" type="password" class="form-control form-control-sm mb-2" autocomplete="new-password"
            placeholder="New password (at least 12 characters)" aria-label="New password" />
          <input v-model="pw.again" type="password" class="form-control form-control-sm mb-2" autocomplete="new-password"
            placeholder="New password again" aria-label="New password again" />
          <div v-if="pwError" class="small text-danger mb-2">{{ pwError }}</div>
          <button type="submit" class="btn btn-sm btn-primary" :disabled="busy || !pw.current || !pw.next">Change password</button>
        </div>
      </form>
    </div>

    <div class="col-lg-6">
      <div class="card h-100">
        <div class="card-body">
          <h2 class="h6"><i class="bi bi-phone"></i> Authenticator code</h2>
          <p class="small mb-2">
            <span v-if="me.totp" class="badge text-bg-success">On</span>
            <span v-else class="badge text-bg-secondary">Off</span>
            <span class="text-body-secondary ms-1">Logging in {{ me.totp ? 'needs' : 'can also need' }} a code from your phone.</span>
          </p>

          <form v-if="totpNew" @submit.prevent="saveTotp(totpNew.secret)">
            <TotpSecret v-model:code="totpCode" :secret="totpNew.secret" :link="totpNew.link" class="mb-2" />
            <input v-model="totpPassword" type="password" class="form-control form-control-sm mb-2" autocomplete="current-password"
              placeholder="Your password" aria-label="Your password" />
            <div v-if="totpError" class="small text-danger mb-2">{{ totpError }}</div>
            <button type="submit" class="btn btn-sm btn-primary me-2" :disabled="busy || totpCode.trim().length < 6 || !totpPassword">
              Turn on
            </button>
            <button type="button" class="btn btn-sm btn-link" @click="totpNew = null">Cancel</button>
          </form>

          <div v-else>
            <button type="button" class="btn btn-sm btn-outline-primary me-2 mb-2" @click="startTotp">
              {{ me.totp ? 'Use a new authenticator' : 'Set up an authenticator' }}
            </button>
            <form v-if="me.totp" class="d-flex flex-wrap gap-2" @submit.prevent="saveTotp('')">
              <input v-model="totpPassword" type="password" class="form-control form-control-sm w-auto flex-grow-1"
                autocomplete="current-password" placeholder="Your password, to turn it off" aria-label="Your password" />
              <button type="submit" class="btn btn-sm btn-outline-danger" :disabled="busy || !totpPassword">Turn off</button>
            </form>
            <div v-if="totpError" class="small text-danger mt-2">{{ totpError }}</div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
