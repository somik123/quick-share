<script setup>
import { ref, onMounted } from 'vue'
import { adminGet, adminSend } from '../../lib/admin.js'
import { fullDate, timeAgo, timeLeft } from '../../lib/format.js'
import { now } from '../../lib/clock.js'

const blocks = ref([])
const allow = ref([])
const allowEnv = ref([])
const form = ref({ cidr: '', minutes: 0, reason: '' })
const allowForm = ref({ cidr: '', note: '' })

async function load() {
  try {
    blocks.value = (await adminGet('/api/admin/blocks')).blocks
    const a = await adminGet('/api/admin/allowlist')
    allow.value = a.allowlist
    allowEnv.value = a.from_env
  } catch {
    // toast shown
  }
}

async function addBlock() {
  if (!form.value.cidr.trim()) return
  await adminSend('POST', '/api/admin/blocks', { cidr: form.value.cidr.trim(), minutes: Number(form.value.minutes) || 0, reason: form.value.reason })
    .then(() => (form.value = { cidr: '', minutes: 0, reason: '' }))
    .catch(() => {})
  load()
}

async function unblock(b) {
  if (!window.confirm(`Unblock ${b.cidr}?`)) return
  await adminSend('DELETE', `/api/admin/blocks/${b.id}`).catch(() => {})
  load()
}

async function addAllow() {
  if (!allowForm.value.cidr.trim()) return
  await adminSend('POST', '/api/admin/allowlist', { cidr: allowForm.value.cidr.trim(), note: allowForm.value.note })
    .then(() => (allowForm.value = { cidr: '', note: '' }))
    .catch(() => {})
  load()
}

async function removeAllow(a) {
  if (!window.confirm(`Remove ${a.cidr} from the allowlist?`)) return
  await adminSend('DELETE', `/api/admin/allowlist/${a.id}`).catch(() => {})
  load()
}

onMounted(load)
</script>

<template>
  <div>
    <h2 class="h6">Blocked addresses</h2>
    <form class="d-flex flex-wrap gap-2 mb-2" @submit.prevent="addBlock">
      <input v-model="form.cidr" class="form-control form-control-sm" style="max-width: 13rem" placeholder="IP or range (CIDR)" aria-label="IP or range" />
      <select v-model.number="form.minutes" class="form-select form-select-sm w-auto" aria-label="How long">
        <option :value="0">Permanently</option>
        <option :value="60">1 hour</option>
        <option :value="1440">1 day</option>
        <option :value="10080">1 week</option>
        <option :value="43200">30 days</option>
      </select>
      <input v-model="form.reason" class="form-control form-control-sm" style="max-width: 18rem" placeholder="Reason (optional)" aria-label="Reason" />
      <button type="submit" class="btn btn-sm btn-outline-danger"><i class="bi bi-slash-circle"></i> Block</button>
    </form>
    <div class="table-responsive mb-4">
      <table class="table table-sm table-admin">
        <thead><tr><th>Address</th><th>Status</th><th>Reason</th><th>Since</th><th>Until</th><th class="text-end">Times</th><th class="text-end">Hits</th><th></th></tr></thead>
        <tbody>
          <tr v-for="b in blocks" :key="b.id" :class="{ 'text-body-secondary': !b.active }">
            <td class="font-monospace">{{ b.cidr }}</td>
            <td>
              <span class="badge" :class="b.active ? 'text-bg-danger' : 'text-bg-secondary'">{{ b.active ? 'blocked' : 'ended' }}</span>
              <span class="badge text-bg-light border ms-1">{{ b.auto ? 'automatic' : 'manual' }}</span>
            </td>
            <td class="text-wrap small" style="min-width: 14rem">{{ b.reason }}</td>
            <td class="small" :title="fullDate(b.created_at)">{{ timeAgo(b.created_at, now) }}</td>
            <td class="small">{{ b.expires_at ? (b.active ? timeLeft(b.expires_at, now) : fullDate(b.expires_at)) : 'permanent' }}</td>
            <td class="text-end">{{ b.block_count }}</td>
            <td class="text-end">{{ b.hits }}</td>
            <td><button type="button" class="btn btn-sm btn-link" @click="unblock(b)">{{ b.active ? 'Unblock' : 'Forget' }}</button></td>
          </tr>
          <tr v-if="!blocks.length"><td colspan="8" class="text-center text-body-secondary py-3">Nobody is blocked.</td></tr>
        </tbody>
      </table>
    </div>

    <h2 class="h6">Allowlist <small class="text-body-secondary fw-normal">(never limited or blocked)</small></h2>
    <form class="d-flex flex-wrap gap-2 mb-2" @submit.prevent="addAllow">
      <input v-model="allowForm.cidr" class="form-control form-control-sm" style="max-width: 13rem" placeholder="IP or range (CIDR)" aria-label="IP or range" />
      <input v-model="allowForm.note" class="form-control form-control-sm" style="max-width: 18rem" placeholder="Note (optional)" aria-label="Note" />
      <button type="submit" class="btn btn-sm btn-outline-success"><i class="bi bi-check-circle"></i> Allow</button>
    </form>
    <table class="table table-sm table-admin">
      <thead><tr><th>Address</th><th>Note</th><th>Added</th><th></th></tr></thead>
      <tbody>
        <tr v-for="cidr in allowEnv" :key="'env-' + cidr">
          <td class="font-monospace">{{ cidr }}</td><td class="small text-body-secondary">from IP_ALLOWLIST (change it in the settings)</td><td></td><td></td>
        </tr>
        <tr v-for="a in allow" :key="a.id">
          <td class="font-monospace">{{ a.cidr }}</td>
          <td class="small">{{ a.note }}</td>
          <td class="small" :title="fullDate(a.created_at)">{{ timeAgo(a.created_at, now) }}</td>
          <td><button type="button" class="btn btn-sm btn-link text-danger" @click="removeAllow(a)">Remove</button></td>
        </tr>
        <tr v-if="!allow.length && !allowEnv.length"><td colspan="4" class="text-center text-body-secondary py-3">Empty.</td></tr>
      </tbody>
    </table>
  </div>
</template>
