<script setup>
import { ref, watch } from 'vue'
import { adminGet } from '../../lib/admin.js'
import { fullDate } from '../../lib/format.js'

const kind = ref('')
const list = ref([])
const kinds = {
  '': 'Everything',
  rate_limit: 'Rate-limit hits',
  block: 'Automatic blocks',
  topic_paused: 'Topic logins paused',
  admin: 'Admin actions',
  admin_login_failed: 'Failed admin logins',
}
const badge = { rate_limit: 'text-bg-warning', block: 'text-bg-danger', topic_paused: 'text-bg-warning', admin: 'text-bg-primary', admin_login_failed: 'text-bg-danger' }

async function load() {
  try {
    list.value = (await adminGet(`/api/admin/activity?limit=500&kind=${kind.value}`)).activity
  } catch {
    // toast shown
  }
}
watch(kind, load, { immediate: true })
</script>

<template>
  <div>
    <div class="d-flex gap-2 mb-3">
      <select v-model="kind" class="form-select form-select-sm w-auto" aria-label="Kind">
        <option v-for="(label, k) in kinds" :key="k" :value="k">{{ label }}</option>
      </select>
      <button type="button" class="btn btn-sm btn-outline-secondary" @click="load"><i class="bi bi-arrow-clockwise"></i> Refresh</button>
    </div>
    <div class="table-responsive">
      <table class="table table-sm table-admin">
        <thead><tr><th>When</th><th>What</th><th>IP</th><th>Detail</th></tr></thead>
        <tbody>
          <tr v-for="a in list" :key="a.id">
            <td class="small">{{ fullDate(a.at) }}</td>
            <td><span class="badge" :class="badge[a.kind] || 'text-bg-secondary'">{{ kinds[a.kind] || a.kind }}</span></td>
            <td class="font-monospace small">{{ a.ip }}</td>
            <td class="small text-wrap">{{ a.detail }}</td>
          </tr>
          <tr v-if="!list.length"><td colspan="4" class="text-center text-body-secondary py-3">Nothing recorded (lines are kept 30 days).</td></tr>
        </tbody>
      </table>
    </div>
  </div>
</template>
