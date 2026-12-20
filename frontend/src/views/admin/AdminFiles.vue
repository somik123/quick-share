<script setup>
import { ref, watch } from 'vue'
import { adminGet, adminSend } from '../../lib/admin.js'
import { fileSize, fullDate, timeAgo, timeLeft } from '../../lib/format.js'
import { fileUrl } from '../../lib/api.js'
import { now } from '../../lib/clock.js'

const q = ref('')
const sort = ref('created')
const page = ref(0)
const pageSize = 100
const list = ref([])
const total = ref(0)

async function load() {
  const params = new URLSearchParams({ q: q.value, sort: sort.value, limit: pageSize, offset: page.value * pageSize })
  try {
    const data = await adminGet(`/api/admin/files?${params}`)
    list.value = data.files
    total.value = data.total
  } catch {
    // toast shown
  }
}

async function remove(f) {
  if (!window.confirm(`Delete "${f.name}" from topic ${f.topic}?`)) return
  await adminSend('DELETE', `/api/admin/files/${f.id}`).catch(() => {})
  load()
}

let timer
watch(q, () => {
  clearTimeout(timer)
  timer = setTimeout(() => {
    page.value = 0
    load()
  }, 300)
})
watch(sort, () => {
  page.value = 0
  load()
})
watch(page, load)
load()
</script>

<template>
  <div>
    <div class="d-flex flex-wrap gap-2 mb-3">
      <input v-model="q" class="form-control form-control-sm" style="max-width: 16rem" placeholder="Search file or topic" aria-label="Search" />
      <select v-model="sort" class="form-select form-select-sm w-auto" aria-label="Sort by">
        <option value="created">Newest</option>
        <option value="size">Largest</option>
        <option value="expires">Expiring soonest</option>
        <option value="name">Name</option>
      </select>
      <span class="align-self-center small text-body-secondary">{{ total }} file{{ total === 1 ? '' : 's' }}</span>
    </div>
    <div class="table-responsive">
      <table class="table table-sm table-hover table-admin">
        <thead><tr><th>Name</th><th>Topic</th><th class="text-end">Size</th><th>Type</th><th>Uploaded</th><th>Expires</th><th>IP</th><th></th></tr></thead>
        <tbody>
          <tr v-for="f in list" :key="f.id">
            <td class="text-truncate" style="max-width: 18rem">
              <i v-if="f.encrypted" class="bi bi-lock-fill text-warning" title="Encrypted"></i>
              <a :href="fileUrl(f.topic, f.id) + '?download=1'">{{ f.name }}</a>
              <span v-if="!f.posted" class="badge text-bg-secondary ms-1" title="Uploaded but not posted yet">unposted</span>
            </td>
            <td><RouterLink :to="`/admin/topics/${f.topic}`">{{ f.topic }}</RouterLink></td>
            <td class="text-end">{{ fileSize(f.size) }}</td>
            <td class="small">{{ f.mime }}<span v-if="f.width"> · {{ f.width }}×{{ f.height }}</span></td>
            <td class="small" :title="fullDate(f.created_at)">{{ timeAgo(f.created_at, now) }}</td>
            <td class="small" :title="fullDate(f.expires_at)">{{ timeLeft(f.expires_at, now) }}</td>
            <td class="font-monospace small">{{ f.ip }}</td>
            <td><button type="button" class="btn btn-sm btn-link text-danger" title="Delete" @click="remove(f)"><i class="bi bi-trash"></i></button></td>
          </tr>
          <tr v-if="!list.length"><td colspan="8" class="text-center text-body-secondary py-3">No files.</td></tr>
        </tbody>
      </table>
    </div>
    <div v-if="total > pageSize" class="d-flex gap-2 justify-content-center">
      <button type="button" class="btn btn-sm btn-outline-secondary" :disabled="page === 0" @click="page--">Previous</button>
      <span class="small align-self-center">Page {{ page + 1 }} of {{ Math.ceil(total / pageSize) }}</span>
      <button type="button" class="btn btn-sm btn-outline-secondary" :disabled="(page + 1) * pageSize >= total" @click="page++">Next</button>
    </div>
  </div>
</template>
