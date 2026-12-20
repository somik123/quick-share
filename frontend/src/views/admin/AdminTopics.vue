<script setup>
import { ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { adminGet, adminSend } from '../../lib/admin.js'
import { fileSize, timeAgo, fullDate, roughDuration } from '../../lib/format.js'
import { now } from '../../lib/clock.js'

const route = useRoute()
const router = useRouter()
const show = ref(route.query.show || '')
const sort = ref(route.query.sort || 'activity')
const q = ref('')
const page = ref(0)
const pageSize = 100
const list = ref([])
const total = ref(0)
const loading = ref(false)

async function load() {
  loading.value = true
  const params = new URLSearchParams({ show: show.value, sort: sort.value, q: q.value, limit: pageSize, offset: page.value * pageSize })
  try {
    const data = await adminGet(`/api/admin/topics?${params}`)
    list.value = data.topics
    total.value = data.total
  } catch {
    // shown as a toast
  } finally {
    loading.value = false
  }
}

async function remove(t) {
  if (!window.confirm(`Delete topic "${t.name}" with its ${t.message_count} messages and ${t.file_count} files?`)) return
  await adminSend('DELETE', `/api/admin/topics/${t.name}`).catch(() => {})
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
watch([show, sort], () => {
  page.value = 0
  router.replace({ query: { ...(show.value && { show: show.value }), sort: sort.value } })
  load()
})
watch(page, load)
load()
</script>

<template>
  <div>
    <div class="d-flex flex-wrap gap-2 mb-3">
      <select v-model="show" class="form-select form-select-sm w-auto" aria-label="Show">
        <option value="">All topics</option>
        <option value="empty">Empty (to review)</option>
        <option value="open">Open (no password)</option>
        <option value="protected">Password-protected</option>
      </select>
      <select v-model="sort" class="form-select form-select-sm w-auto" aria-label="Sort by">
        <option value="activity">Last activity</option>
        <option value="created">Newest</option>
        <option value="size">Largest</option>
        <option value="messages">Most messages</option>
        <option value="empty">Empty longest</option>
        <option value="name">Name</option>
      </select>
      <input v-model="q" class="form-control form-control-sm" style="max-width: 14rem" placeholder="Search names" aria-label="Search" />
      <span class="align-self-center small text-body-secondary">{{ total }} topic{{ total === 1 ? '' : 's' }}</span>
    </div>

    <div class="table-responsive">
      <table class="table table-sm table-hover table-admin">
        <thead>
          <tr>
            <th>Name</th><th></th><th class="text-end">Messages</th><th class="text-end">Files</th><th class="text-end">Size</th>
            <th>Last activity</th><th>Created</th><th>Empty for</th><th>Created by</th><th></th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="t in list" :key="t.name">
            <td><RouterLink :to="`/admin/topics/${t.name}`">{{ t.name }}</RouterLink></td>
            <td><i class="bi" :class="t.protected ? 'bi-lock' : 'bi-unlock text-body-secondary'" :title="t.protected ? 'Password' : 'Open'"></i></td>
            <td class="text-end">{{ t.message_count }}</td>
            <td class="text-end">{{ t.file_count }}</td>
            <td class="text-end">{{ fileSize(t.bytes_used) }}</td>
            <td :title="fullDate(t.last_activity_at)">{{ timeAgo(t.last_activity_at, now) }}</td>
            <td :title="fullDate(t.created_at)">{{ timeAgo(t.created_at, now) }}</td>
            <td>
              <span v-if="t.empty_since" class="badge text-bg-warning" :title="'Empty since ' + fullDate(t.empty_since)">
                {{ roughDuration(now - t.empty_since) }}
              </span>
            </td>
            <td class="font-monospace small">{{ t.created_by_ip }}</td>
            <td class="text-end">
              <RouterLink :to="`/t/${t.name}`" class="btn btn-sm btn-link" title="Open in the app"><i class="bi bi-box-arrow-up-right"></i></RouterLink>
              <button type="button" class="btn btn-sm btn-link text-danger" title="Delete" @click="remove(t)"><i class="bi bi-trash"></i></button>
            </td>
          </tr>
          <tr v-if="!list.length && !loading"><td colspan="10" class="text-center text-body-secondary py-3">No topics.</td></tr>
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
