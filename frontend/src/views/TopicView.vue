<script setup>
import { ref, computed, watch, nextTick, onBeforeUnmount } from 'vue'
import { useRouter } from 'vue-router'
import MessageCard from '../components/MessageCard.vue'
import MessageComposer from '../components/MessageComposer.vue'
import { api, topicPath } from '../lib/api.js'
import { config } from '../lib/config.js'
import { rememberTopic, forgetTopic, recentTopics } from '../lib/device.js'
import { TopicLive } from '../lib/live.js'
import { copyText } from '../lib/clipboard.js'
import { now } from '../lib/clock.js'
import { showToast } from '../lib/toast.js'

const props = defineProps({ name: { type: String, required: true } })
const router = useRouter()

const state = ref('loading') // loading | password | ready | missing | error
const info = ref(null)
const messages = ref([])
const moreOlder = ref(false)
const loadingOlder = ref(false)
const errorText = ref('')
const password = ref('')
const passError = ref('')
const passBusy = ref(false)
const listEl = ref(null)
let live = null
let etag = ''

const topic = computed(() => props.name.toLowerCase())
const visible = computed(() => messages.value.filter((m) => m.expires_at > now.value))
const latestId = computed(() => (messages.value.length ? messages.value[messages.value.length - 1].id : 0))

function nearBottom() {
  return window.innerHeight + window.scrollY >= document.body.scrollHeight - 200
}
async function scrollToBottom() {
  await nextTick()
  window.scrollTo({ top: document.body.scrollHeight })
}

function merge(list) {
  const byId = new Map(messages.value.map((m) => [m.id, m]))
  for (const m of list) byId.set(m.id, m)
  messages.value = [...byId.values()].sort((a, b) => a.id - b.id)
}

async function loadLatest() {
  const { data, headers } = await api.get(`${topicPath(topic.value)}/messages?limit=50`)
  etag = headers.get('ETag') || ''
  messages.value = data.messages
  moreOlder.value = data.more
}

async function fetchNewer() {
  const stick = nearBottom()
  let after = latestId.value
  for (let i = 0; i < 20; i++) {
    const { data } = await api.get(`${topicPath(topic.value)}/messages?after=${after}&limit=200`)
    merge(data.messages)
    if (!data.more || !data.messages.length) break
    after = data.messages[data.messages.length - 1].id
  }
  if (stick) scrollToBottom()
}

async function loadOlder() {
  if (!messages.value.length) return
  loadingOlder.value = true
  const before = messages.value[0].id
  const prevHeight = document.body.scrollHeight
  try {
    const { data } = await api.get(`${topicPath(topic.value)}/messages?before=${before}&limit=50`)
    merge(data.messages)
    moreOlder.value = data.more
    await nextTick()
    window.scrollBy(0, document.body.scrollHeight - prevHeight)
  } catch (e) {
    showToast(e.message, 'error')
  } finally {
    loadingOlder.value = false
  }
}

// Polling fallback / catch-up: a cheap check that returns 304 when nothing changed.
async function poll() {
  try {
    const res = await api.get(`${topicPath(topic.value)}/messages?limit=50`, { headers: etag ? { 'If-None-Match': etag } : {} })
    if (res.status === 304) return
    etag = res.headers.get('ETag') || ''
    const stick = nearBottom()
    const fresh = res.data.messages
    const oldest = fresh.length ? fresh[0].id : Infinity
    // keep older pages the user loaded, replace everything the server just sent
    messages.value = [...messages.value.filter((m) => m.id < oldest), ...fresh]
    if (stick) scrollToBottom()
  } catch (e) {
    if (e.status === 403 || e.status === 404) lostAccess(e)
  }
}

function lostAccess(e) {
  live?.stop()
  if (e?.status === 404) {
    state.value = 'missing'
  } else {
    state.value = 'password'
    passError.value = 'You need to open this topic again (its password may have changed).'
  }
}

function startLive() {
  live?.stop()
  live = new TopicLive(
    topic.value,
    {
      onHello: (id) => id > latestId.value && fetchNewer().catch(() => {}),
      onNew: (id) => id > latestId.value && fetchNewer().catch(() => {}),
      onDeleted: (ids) => (messages.value = messages.value.filter((m) => !ids.includes(m.id))),
      onChanged: () => poll(),
      onClosed: () => checkAccess(),
      onPoll: () => poll(),
    },
    { pollSeconds: config.poll_fallback_seconds },
  )
  live.start()
}

async function enter() {
  try {
    await loadLatest()
    state.value = 'ready'
    rememberTopic(info.value.name, info.value.protected)
    scrollToBottom()
    startLive()
  } catch (e) {
    if (e.status === 403) state.value = 'password'
    else {
      state.value = 'error'
      errorText.value = e.message
    }
  }
}

async function checkAccess() {
  live?.stop()
  state.value = 'loading'
  messages.value = []
  try {
    const { data } = await api.get(`${topicPath(topic.value)}/info`)
    info.value = data
    if (data.has_access) return enter()
    if (!data.protected) {
      await api.post(`${topicPath(topic.value)}/open`, { password: '' })
      return enter()
    }
    state.value = 'password'
  } catch (e) {
    if (e.status === 404) state.value = 'missing'
    else {
      state.value = 'error'
      errorText.value = e.message
    }
  }
}

async function submitPassword() {
  passBusy.value = true
  passError.value = ''
  try {
    await api.post(`${topicPath(topic.value)}/open`, { password: password.value })
    password.value = ''
    info.value = { ...(info.value || { name: topic.value }), protected: true, has_access: true }
    await enter()
  } catch (e) {
    passError.value = e.message
  } finally {
    passBusy.value = false
  }
}

function createMissing() {
  router.push({ path: '/', query: { create: topic.value } })
}

// A missing topic this device had opened before: it expired or was deleted (by its users or the admin).
const remembered = computed(() => state.value === 'missing' && recentTopics().some((t) => t.name === topic.value))

function forgetMissing() {
  forgetTopic(topic.value)
  showToast(`Removed ${topic.value} from this device`)
  router.push('/')
}

function onPosted(m) {
  merge([m])
  scrollToBottom()
}

function onDeleted(id) {
  messages.value = messages.value.filter((m) => m.id !== id)
}

async function copyLink() {
  await copyText(`${location.origin}/t/${topic.value}`)
  showToast('Link copied')
}

async function leave() {
  if (!window.confirm('Forget this topic on this device? You’ll need its password to open it again.')) return
  live?.stop()
  await api.post(`${topicPath(topic.value)}/close`).catch(() => {})
  forgetTopic(topic.value)
  router.push('/')
}

watch(topic, checkAccess, { immediate: true })
onBeforeUnmount(() => live?.stop())
</script>

<template>
  <div class="row justify-content-center">
    <div class="col-xl-8 col-lg-9">
      <div class="d-flex align-items-center gap-2 mb-3">
        <h1 class="h4 mb-0 text-truncate">
          <i class="bi" :class="info?.protected ? 'bi-lock' : 'bi-chat-square-text'"></i>
          {{ topic }}
        </h1>
        <span class="flex-grow-1"></span>
        <button type="button" class="btn btn-sm btn-outline-secondary" title="Copy link to this topic" @click="copyLink">
          <i class="bi bi-link-45deg"></i><span class="d-none d-sm-inline"> Link</span>
        </button>
        <button type="button" class="btn btn-sm btn-outline-secondary" title="Forget on this device" @click="leave">
          <i class="bi bi-box-arrow-right"></i>
        </button>
      </div>

      <div v-if="state === 'loading'" class="text-center text-body-secondary py-5">
        <div class="spinner-border"></div>
      </div>

      <form v-else-if="state === 'password'" class="card shadow-sm mx-auto" style="max-width: 26rem" @submit.prevent="submitPassword">
        <div class="card-body">
          <p class="mb-2"><i class="bi bi-lock"></i> This topic needs its password.</p>
          <input v-model="password" type="password" class="form-control mb-2" autocomplete="current-password"
            placeholder="Password" aria-label="Topic password" autofocus />
          <div v-if="passError" class="small text-danger mb-2">{{ passError }}</div>
          <button type="submit" class="btn btn-primary" :disabled="passBusy || !password">
            <span v-if="passBusy" class="spinner-border spinner-border-sm me-1"></span>Open
          </button>
        </div>
      </form>

      <div v-else-if="state === 'missing'" class="alert alert-info">
        <p v-if="remembered" class="mb-2">
          The topic <strong>{{ topic }}</strong> no longer exists. It may have expired, or been deleted by its users or the admin.
        </p>
        <p v-else class="mb-2">There’s no topic called <strong>{{ topic }}</strong>.</p>
        <div class="d-flex flex-wrap gap-2">
          <button v-if="config.allow_topic_create" type="button" class="btn btn-sm btn-primary" @click="createMissing">
            <i class="bi bi-plus-lg"></i> {{ remembered ? 'Create it again' : 'Create it' }}
          </button>
          <button v-if="remembered" type="button" class="btn btn-sm btn-outline-secondary" @click="forgetMissing">
            <i class="bi bi-x-lg"></i> Remove from this device
          </button>
          <RouterLink v-else to="/" class="btn btn-sm btn-outline-secondary">Start page</RouterLink>
        </div>
      </div>

      <div v-else-if="state === 'error'" class="alert alert-danger">
        {{ errorText }} <a href="#" @click.prevent="checkAccess">Try again</a>
      </div>

      <template v-else>
        <div ref="listEl">
          <div v-if="moreOlder" class="text-center mb-3">
            <button type="button" class="btn btn-sm btn-outline-secondary" :disabled="loadingOlder" @click="loadOlder">
              <span v-if="loadingOlder" class="spinner-border spinner-border-sm me-1"></span>Load older messages
            </button>
          </div>
          <p v-if="!visible.length" class="text-center text-body-secondary py-4">
            Nothing here yet. Paste something below.
          </p>
          <MessageCard v-for="m in visible" :key="m.id" :message="m" :topic="topic" :protected-topic="!!info?.protected"
            @deleted="onDeleted" />
        </div>
        <MessageComposer :topic="topic" @posted="onPosted" />
      </template>
    </div>
  </div>
</template>
