<script setup>
import { ref, computed } from 'vue'
import { useRouter, useRoute } from 'vue-router'
import { api, topicPath } from '../lib/api.js'
import { config } from '../lib/config.js'
import { recentTopics, rememberTopic, forgetTopic } from '../lib/device.js'

const router = useRouter()
const route = useRoute()
const name = ref(typeof route.query.create === 'string' ? route.query.create : '')
const password = ref('')
const busy = ref('')
const error = ref('')
const recent = ref(recentTopics())

const cleanName = computed(() => name.value.trim().toLowerCase())
const nameHint = computed(() => `${config.topic_name_min}–${config.topic_name_max} characters: letters, numbers, - and _`)
const validName = computed(() => {
  const n = cleanName.value
  return n.length >= config.topic_name_min && n.length <= config.topic_name_max && /^[a-z0-9_-]+$/.test(n)
})

async function open() {
  if (!validName.value) {
    error.value = `Topic names are ${nameHint.value}.`
    return
  }
  if (!password.value) {
    // the topic page opens it, asks for its password, or offers to create it
    router.push(`/t/${cleanName.value}`)
    return
  }
  busy.value = 'open'
  error.value = ''
  try {
    const { data } = await api.post(`${topicPath(cleanName.value)}/open`, { password: password.value })
    rememberTopic(data.name, data.protected)
    router.push(`/t/${data.name}`)
  } catch (e) {
    error.value = e.code === 'not_found' ? 'There’s no topic with that name. Create it?' : e.message
  } finally {
    busy.value = ''
  }
}

async function create() {
  if (!validName.value) {
    error.value = `Topic names are ${nameHint.value}.`
    return
  }
  busy.value = 'create'
  error.value = ''
  try {
    const { data } = await api.post('/api/topics', { name: cleanName.value, password: password.value })
    rememberTopic(data.name, data.protected)
    router.push(`/t/${data.name}`)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = ''
  }
}

function forget(t) {
  forgetTopic(t.name)
  api.post(`${topicPath(t.name)}/close`).catch(() => {})
  recent.value = recentTopics()
}
</script>

<template>
  <div class="row justify-content-center">
    <div class="col-lg-6 col-md-8">
      <h1 class="h3 mt-2">Share between your devices</h1>
      <p class="text-body-secondary">
        Open a topic on one device, paste text, code or files, and pick them up on another, in any browser. No app,
        no account. Protect a topic with a password, or encrypt a single message with a passphrase.
      </p>

      <form class="card shadow-sm mb-4" @submit.prevent="open">
        <div class="card-body">
          <label class="form-label fw-semibold" for="topic-name">Topic</label>
          <input id="topic-name" v-model="name" class="form-control mb-1" autocapitalize="off" autocomplete="off"
            spellcheck="false" placeholder="e.g. work-snippets" :maxlength="config.topic_name_max" />
          <div class="form-text mb-3">{{ nameHint }}</div>

          <label class="form-label fw-semibold" for="topic-pass">
            Password <span class="fw-normal text-body-secondary">{{ config.require_topic_password ? '' : '(optional)' }}</span>
          </label>
          <input id="topic-pass" v-model="password" type="password" class="form-control mb-3" autocomplete="current-password"
            placeholder="Leave empty for an open topic" />

          <div v-if="error" class="alert alert-warning py-2 small">{{ error }}</div>
          <div class="d-flex gap-2">
            <button type="submit" class="btn btn-primary" :disabled="!!busy">
              <span v-if="busy === 'open'" class="spinner-border spinner-border-sm me-1"></span>Open
            </button>
            <button v-if="config.allow_topic_create" type="button" class="btn btn-outline-primary" :disabled="!!busy"
              @click="create">
              <span v-if="busy === 'create'" class="spinner-border spinner-border-sm me-1"></span>Create
            </button>
          </div>
          <div v-if="!password && config.allow_topic_create && !config.require_topic_password" class="form-text mt-2">
            A topic without a password can be read by anyone who guesses its name.
          </div>
        </div>
      </form>

      <section v-if="recent.length">
        <h2 class="h6 text-body-secondary">On this device</h2>
        <div class="list-group shadow-sm">
          <div v-for="t in recent" :key="t.name" class="list-group-item d-flex align-items-center gap-2">
            <i class="bi" :class="t.protected ? 'bi-lock' : 'bi-chat-square-text'"></i>
            <RouterLink :to="`/t/${t.name}`" class="flex-grow-1 text-decoration-none">{{ t.name }}</RouterLink>
            <button type="button" class="btn btn-sm btn-link text-body-secondary" :aria-label="'Forget ' + t.name"
              title="Forget on this device" @click="forget(t)">
              <i class="bi bi-x-lg"></i>
            </button>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
