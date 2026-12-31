<script setup>
// Shows a new authenticator secret (as text and as an otpauth:// link) and asks for one code.
import { computed } from 'vue'
import { copyText } from '../lib/clipboard.js'
import { showToast } from '../lib/toast.js'

const props = defineProps({ secret: { type: String, required: true }, link: { type: String, required: true } })
const code = defineModel('code', { type: String, default: '' })

const grouped = computed(() => props.secret.replace(/(.{4})/g, '$1 ').trim())

async function copy() {
  try {
    await copyText(props.secret)
    showToast('Key copied.')
  } catch {
    showToast('Couldn’t copy; select the key and copy it by hand.', 'error')
  }
}
</script>

<template>
  <div>
    <ol class="small ps-3 mb-2">
      <li>In your authenticator app (Google Authenticator, Microsoft Authenticator, 2FAS, Aegis, …) add an account
        by <strong>entering a setup key</strong>, and paste or type this key (time-based):</li>
    </ol>
    <div class="d-flex align-items-center gap-2 mb-2">
      <code class="totp-secret flex-grow-1 p-2 rounded bg-body-tertiary text-break">{{ grouped }}</code>
      <button type="button" class="btn btn-sm btn-outline-secondary" title="Copy the key" @click="copy">
        <i class="bi bi-clipboard"></i>
      </button>
    </div>
    <p class="small mb-2">
      On the phone with the app, you can also <a :href="link">open this link</a> to add it.
    </p>
    <ol class="small ps-3 mb-2" start="2">
      <li>Type the 6-digit code the app shows:</li>
    </ol>
    <input v-model="code" class="form-control" inputmode="numeric" autocomplete="one-time-code" maxlength="7"
      placeholder="123456" aria-label="Code from the authenticator app" />
  </div>
</template>
