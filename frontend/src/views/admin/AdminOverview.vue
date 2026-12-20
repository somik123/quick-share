<script setup>
import { ref, computed, onMounted } from 'vue'
import { adminGet } from '../../lib/admin.js'
import { fileSize } from '../../lib/format.js'

const data = ref(null)
const st = computed(() => data.value?.stats || {})
const storagePct = computed(() => {
  const max = data.value?.storage_max_mb
  return max ? Math.min(100, Math.round((st.value.file_bytes / (max * 1024 * 1024)) * 100)) : null
})

onMounted(async () => {
  data.value = await adminGet('/api/admin/overview').catch(() => null)
})
</script>

<template>
  <div v-if="data">
    <div class="row g-3 mb-3">
      <div v-for="card in [
        { label: 'Topics', value: st.topics, icon: 'bi-collection', to: '/admin/topics' },
        { label: 'Empty topics', value: st.empty_topics, icon: 'bi-inbox', to: '/admin/topics?show=empty' },
        { label: 'Messages', value: st.messages, icon: 'bi-chat-left-text' },
        { label: 'Files', value: st.files, icon: 'bi-folder2', to: '/admin/files' },
        { label: 'Live connections', value: data.live_connections, icon: 'bi-broadcast' },
        { label: 'Blocked IPs', value: st.blocks, icon: 'bi-slash-circle', to: '/admin/blocks' },
        { label: 'Rate-limit hits (24 h)', value: st.rate_limit_hits_24h, icon: 'bi-speedometer', to: '/admin/activity' },
        { label: 'Blocks (24 h)', value: st.blocks_24h, icon: 'bi-shield-exclamation', to: '/admin/activity' },
      ]" :key="card.label" class="col-6 col-md-3">
        <component :is="card.to ? 'RouterLink' : 'div'" :to="card.to" class="card h-100 text-decoration-none shadow-sm">
          <div class="card-body">
            <div class="small text-body-secondary"><i class="bi" :class="card.icon"></i> {{ card.label }}</div>
            <div class="fs-3 fw-semibold text-body">{{ card.value }}</div>
          </div>
        </component>
      </div>
    </div>

    <div class="card shadow-sm">
      <div class="card-body">
        <h2 class="h6">Storage</h2>
        <p class="mb-1">
          Files use <strong>{{ fileSize(st.file_bytes) }}</strong>
          <span v-if="data.storage_max_mb"> of {{ fileSize(data.storage_max_mb * 1024 * 1024) }} allowed</span>.
          Limit per topic: {{ data.topic_max_mb ? fileSize(data.topic_max_mb * 1024 * 1024) : 'none' }}.
        </p>
        <div v-if="storagePct !== null" class="progress mb-2" role="progressbar" :aria-valuenow="storagePct" aria-valuemin="0" aria-valuemax="100">
          <div class="progress-bar" :class="{ 'bg-warning': storagePct > 80 }" :style="{ width: storagePct + '%' }"></div>
        </div>
        <p class="mb-0 small text-body-secondary">
          Free disk space on the files volume:
          {{ data.disk_free_bytes >= 0 ? fileSize(data.disk_free_bytes) : 'unknown' }}
          (uploads stop below {{ data.min_free_disk_mb }} MB).
          Automatic blocking: {{ data.auto_block ? 'on' : 'off' }}. Country filter: {{ data.geo_filter ? 'on' : 'off' }}.
        </p>
      </div>
    </div>
  </div>
  <div v-else class="text-center py-5"><div class="spinner-border"></div></div>
</template>
