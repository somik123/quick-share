<script setup>
import { ref, onMounted } from 'vue'
import { adminGet } from '../../lib/admin.js'

const settings = ref([])
onMounted(async () => {
  settings.value = (await adminGet('/api/admin/settings').catch(() => ({ settings: [] }))).settings
})
</script>

<template>
  <div>
    <p class="small text-body-secondary">
      The active settings. Change them in <code>.env</code> / <code>docker-compose.yml</code> and restart the container.
    </p>
    <table class="table table-sm">
      <thead><tr><th>Variable</th><th>Value</th></tr></thead>
      <tbody>
        <tr v-for="s in settings" :key="s.name">
          <td class="font-monospace small">{{ s.name }}</td>
          <td class="font-monospace small text-break">{{ s.value === '' ? '(empty)' : s.value }}</td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
