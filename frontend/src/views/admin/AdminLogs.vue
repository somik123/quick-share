<script setup>
import { ref, watch } from 'vue'
import { adminGet } from '../../lib/admin.js'

const days = ref([])
const day = ref('')
const level = ref('')
const q = ref('')
const lines = ref([])
const truncated = ref(false)

async function load() {
  const params = new URLSearchParams({ day: day.value, level: level.value, q: q.value })
  try {
    const data = await adminGet(`/api/admin/logs?${params}`)
    days.value = data.days
    day.value = data.day
    lines.value = data.lines
    truncated.value = data.truncated
  } catch {
    // toast shown
  }
}

let timer
watch(q, () => {
  clearTimeout(timer)
  timer = setTimeout(load, 300)
})
watch([day, level], load)
load()
</script>

<template>
  <div>
    <div class="d-flex flex-wrap gap-2 mb-2">
      <select v-model="day" class="form-select form-select-sm w-auto" aria-label="Day">
        <option v-for="d in days" :key="d" :value="d">{{ d }}</option>
      </select>
      <select v-model="level" class="form-select form-select-sm w-auto" aria-label="Level">
        <option value="">All levels</option>
        <option value="info">Info</option>
        <option value="warn">Warnings</option>
        <option value="error">Errors</option>
      </select>
      <input v-model="q" class="form-control form-control-sm" style="max-width: 16rem" placeholder="Search" aria-label="Search" />
      <button type="button" class="btn btn-sm btn-outline-secondary" @click="load"><i class="bi bi-arrow-clockwise"></i></button>
      <a v-if="day" class="btn btn-sm btn-outline-secondary" :href="`/api/admin/logs/download?day=${day}`"><i class="bi bi-download"></i> Download</a>
    </div>
    <p v-if="truncated" class="small text-body-secondary mb-1">Showing the last 2000 matching lines.</p>
    <pre class="log-view border rounded p-2 bg-body-tertiary">{{ lines.join('\n') || 'No lines.' }}</pre>
  </div>
</template>
