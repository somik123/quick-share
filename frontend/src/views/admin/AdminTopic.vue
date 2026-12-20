<script setup>
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { adminGet, adminSend } from '../../lib/admin.js'
import { fileSize, fullDate, timeAgo, timeLeft } from '../../lib/format.js'
import { fileUrl } from '../../lib/api.js'
import { now } from '../../lib/clock.js'
import { showToast } from '../../lib/toast.js'
import { config } from '../../lib/config.js'

const props = defineProps({ name: { type: String, required: true } })
const router = useRouter()
const data = ref(null)
const newPassword = ref('')

async function load() {
  data.value = await adminGet(`/api/admin/topics/${props.name}`).catch(() => null)
}

async function deleteMessage(m) {
  if (!window.confirm('Delete this message?')) return
  await adminSend('DELETE', `/api/admin/messages/${m.id}`).catch(() => {})
  load()
}

async function deleteFile(f) {
  if (!window.confirm(`Delete file "${f.name}"?`)) return
  await adminSend('DELETE', `/api/admin/files/${f.id}`).catch(() => {})
  load()
}

async function setPassword(remove) {
  const pw = remove ? '' : newPassword.value
  if (!remove && !pw) return
  const what = remove ? 'Remove the password? Anyone who knows the name can then read it.' : 'Change the password? Everyone has to open the topic again.'
  if (!window.confirm(what)) return
  await adminSend('PUT', `/api/admin/topics/${props.name}/password`, { password: pw }).catch(() => {})
  newPassword.value = ''
  showToast(remove ? 'Password removed' : 'Password changed')
  load()
}

async function deleteTopic() {
  if (!window.confirm(`Delete topic "${props.name}" and everything in it?`)) return
  await adminSend('DELETE', `/api/admin/topics/${props.name}`).catch(() => {})
  router.push('/admin/topics')
}

const preview = (m) => (m.encrypted ? '(encrypted)' : m.body.length > 400 ? m.body.slice(0, 400) + '…' : m.body)

onMounted(load)
</script>

<template>
  <div v-if="data">
    <div class="d-flex flex-wrap align-items-center gap-2 mb-3">
      <RouterLink to="/admin/topics" class="btn btn-sm btn-link px-0"><i class="bi bi-arrow-left"></i> Topics</RouterLink>
      <h1 class="h5 mb-0"><i class="bi" :class="data.protected ? 'bi-lock' : 'bi-unlock'"></i> {{ data.topic.name }}</h1>
      <span class="flex-grow-1"></span>
      <RouterLink :to="`/t/${data.topic.name}`" class="btn btn-sm btn-outline-secondary"><i class="bi bi-box-arrow-up-right"></i> Open in app</RouterLink>
      <button type="button" class="btn btn-sm btn-outline-danger" @click="deleteTopic"><i class="bi bi-trash"></i> Delete topic</button>
    </div>

    <div class="row g-3 mb-3">
      <div class="col-md-6">
        <div class="card h-100"><div class="card-body small">
          <div>Created {{ fullDate(data.topic.created_at) }} by <span class="font-monospace">{{ data.topic.created_by_ip }}</span></div>
          <div>Last activity {{ timeAgo(data.topic.last_activity_at, now) }}</div>
          <div>{{ data.topic.message_count }} messages, {{ data.topic.file_count }} files, {{ fileSize(data.topic.bytes_used) }}</div>
          <div v-if="data.topic.empty_since" class="text-warning-emphasis">Empty since {{ fullDate(data.topic.empty_since) }}</div>
        </div></div>
      </div>
      <div class="col-md-6">
        <form class="card h-100" @submit.prevent="setPassword(false)"><div class="card-body">
          <label class="form-label small fw-semibold" for="new-pass">{{ data.protected ? 'Change password' : 'Set a password' }}</label>
          <div class="input-group input-group-sm">
            <input id="new-pass" v-model="newPassword" type="password" class="form-control" autocomplete="new-password" />
            <button type="submit" class="btn btn-outline-primary" :disabled="!newPassword">Save</button>
          </div>
          <button v-if="data.protected && !config.require_topic_password" type="button" class="btn btn-sm btn-link px-0 mt-1"
            @click="setPassword(true)">Remove password</button>
        </div></form>
      </div>
    </div>

    <div class="table-responsive">
      <table class="table table-sm align-top">
        <thead><tr><th>#</th><th>Author</th><th>Message</th><th>Files</th><th>IP</th><th>Posted</th><th>Expires</th><th></th></tr></thead>
        <tbody>
          <tr v-for="m in data.messages" :key="m.id">
            <td>{{ m.id }}</td>
            <td class="text-nowrap">{{ m.author_name }}</td>
            <td><pre class="mb-0 small text-wrap" style="max-width: 36rem; max-height: 8rem; overflow: auto">{{ preview(m) }}</pre></td>
            <td class="small">
              <div v-for="f in m.files" :key="f.id" class="text-nowrap">
                <a :href="fileUrl(data.topic.name, f.id) + '?download=1'">{{ f.name }}</a> ({{ fileSize(f.size) }})
                <button type="button" class="btn btn-sm btn-link text-danger p-0" title="Delete file" @click="deleteFile(f)"><i class="bi bi-x"></i></button>
              </div>
            </td>
            <td class="font-monospace small">{{ m.ip }}</td>
            <td class="text-nowrap small" :title="fullDate(m.created_at)">{{ timeAgo(m.created_at, now) }}</td>
            <td class="text-nowrap small" :title="fullDate(m.expires_at)">{{ timeLeft(m.expires_at, now) }}</td>
            <td><button type="button" class="btn btn-sm btn-link text-danger" title="Delete" @click="deleteMessage(m)"><i class="bi bi-trash"></i></button></td>
          </tr>
          <tr v-if="!data.messages.length"><td colspan="8" class="text-center text-body-secondary py-3">No messages.</td></tr>
        </tbody>
      </table>
    </div>
  </div>
  <div v-else class="text-center py-5"><div class="spinner-border"></div></div>
</template>
