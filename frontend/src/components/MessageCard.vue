<script setup>
import { ref, computed, watch, nextTick, onMounted, onBeforeUnmount } from 'vue'
import AvatarIcon from './AvatarIcon.vue'
import PassphraseDialog from './PassphraseDialog.vue'
import { render, fileIdsIn } from '../lib/markdown.js'
import { decryptText, decryptBytes, cryptoAvailable } from '../lib/crypto.js'
import { passphrases, rememberPassphrase, passphraseVersion } from '../lib/secrets.js'
import { copyRich, copyText } from '../lib/clipboard.js'
import { fileUrl, api, topicPath } from '../lib/api.js'
import { deleteToken } from '../lib/device.js'
import { timeAgo, timeLeft, fullDate, fileSize } from '../lib/format.js'
import { now } from '../lib/clock.js'
import { showToast } from '../lib/toast.js'

const props = defineProps({
  message: { type: Object, required: true },
  topic: { type: String, required: true },
  protectedTopic: { type: Boolean, default: false },
})
const emit = defineEmits(['deleted'])

const bodyEl = ref(null)
const decrypted = ref(null) // plain Markdown once decrypted
const askPass = ref(false)
const passError = ref('')
const passBusy = ref(false)
const tall = ref(false)
const expanded = ref(false)
const blobUrls = []

const m = computed(() => props.message)
const filesById = computed(() => Object.fromEntries((m.value.files || []).map((f) => [f.id, f])))
const markdown = computed(() => (m.value.encrypted ? decrypted.value : m.value.body))
const html = computed(() => (markdown.value === null ? '' : render(markdown.value, { topic: props.topic, files: filesById.value })))
const extraFiles = computed(() => {
  if (markdown.value === null) return []
  const used = new Set(fileIdsIn(markdown.value))
  return (m.value.files || []).filter((f) => !used.has(f.id))
})
const locked = computed(() => m.value.encrypted && decrypted.value === null)
const canDelete = computed(() => props.protectedTopic || !!deleteToken(props.topic, m.value.id))

async function tryDecrypt(pass) {
  decrypted.value = await decryptText(m.value.body, pass)
  rememberPassphrase(props.topic, pass)
}

async function autoDecrypt() {
  if (!m.value.encrypted || decrypted.value !== null || !cryptoAvailable()) return
  for (const pass of passphrases(props.topic)) {
    try {
      await tryDecrypt(pass)
      return
    } catch {
      // try the next one
    }
  }
}

async function submitPass(pass) {
  passBusy.value = true
  passError.value = ''
  try {
    await tryDecrypt(pass)
    askPass.value = false
  } catch {
    passError.value = 'Wrong passphrase.'
  } finally {
    passBusy.value = false
  }
}

function sniffImageType(bytes) {
  if (bytes[0] === 0x89 && bytes[1] === 0x50) return 'image/png'
  if (bytes[0] === 0xff && bytes[1] === 0xd8) return 'image/jpeg'
  if (bytes[0] === 0x47 && bytes[1] === 0x49) return 'image/gif'
  if (bytes[8] === 0x57 && bytes[9] === 0x45) return 'image/webp'
  return 'application/octet-stream'
}

async function fetchDecrypted(id) {
  const res = await fetch(fileUrl(props.topic, id), { credentials: 'same-origin' })
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  const data = new Uint8Array(await res.arrayBuffer())
  for (const pass of passphrases(props.topic)) {
    try {
      return await decryptBytes(data, pass)
    } catch {
      // next
    }
  }
  throw new Error('Wrong passphrase')
}

// After rendering: measure the height, and load encrypted pictures.
async function afterRender() {
  await nextTick()
  const el = bodyEl.value
  if (!el) return
  tall.value = el.scrollHeight > 380
  if (!m.value.encrypted) return
  for (const img of el.querySelectorAll('img[data-qs-file]')) {
    const id = img.getAttribute('data-qs-file')
    if (!filesById.value[id]?.encrypted) continue
    try {
      const bytes = await fetchDecrypted(id)
      const url = URL.createObjectURL(new Blob([bytes], { type: sniffImageType(bytes) }))
      blobUrls.push(url)
      img.src = url
    } catch {
      img.alt = `${img.alt || 'picture'} (couldn’t decrypt)`
    }
  }
}

async function downloadEncrypted(id, name) {
  try {
    const bytes = await fetchDecrypted(id)
    const url = URL.createObjectURL(new Blob([bytes]))
    const a = document.createElement('a')
    a.href = url
    a.download = name || 'file'
    document.body.appendChild(a)
    a.click()
    a.remove()
    setTimeout(() => URL.revokeObjectURL(url), 10000)
  } catch (e) {
    showToast(`Couldn’t decrypt the file: ${e.message}`, 'error')
  }
}

async function onBodyClick(e) {
  const btn = e.target.closest('[data-copy-code]')
  if (btn) {
    const pre = btn.closest('.code-block')?.querySelector('pre')
    if (pre) {
      await copyText(pre.innerText.replace(/\n$/, ''))
      btn.textContent = 'Copied'
      setTimeout(() => (btn.textContent = 'Copy'), 1500)
    }
    return
  }
  const link = e.target.closest('a[data-qs-file]')
  if (link && filesById.value[link.getAttribute('data-qs-file')]?.encrypted) {
    e.preventDefault()
    downloadEncrypted(link.getAttribute('data-qs-file'), link.textContent.trim())
  }
}

async function copyFormatted() {
  try {
    await copyRich(bodyEl.value)
    showToast('Copied')
  } catch {
    showToast('Copy failed', 'error')
  }
}

async function copyMarkdown() {
  try {
    await copyText(markdown.value)
    showToast('Markdown copied')
  } catch {
    showToast('Copy failed', 'error')
  }
}

async function remove() {
  if (!window.confirm('Delete this message for everyone?')) return
  const token = deleteToken(props.topic, m.value.id)
  try {
    await api.del(`${topicPath(props.topic)}/messages/${m.value.id}`, { headers: token ? { 'X-Delete-Token': token } : {} })
    emit('deleted', m.value.id)
  } catch (e) {
    showToast(e.message, 'error')
  }
}

watch(html, afterRender)
watch(passphraseVersion, autoDecrypt)
onMounted(async () => {
  await autoDecrypt()
  afterRender()
})
onBeforeUnmount(() => blobUrls.forEach((u) => URL.revokeObjectURL(u)))
</script>

<template>
  <article class="card message-card mb-3 shadow-sm">
    <div class="card-body pb-2">
      <header class="d-flex align-items-center gap-2 mb-2">
        <AvatarIcon :seed="m.avatar_seed" :size="34" />
        <div class="lh-sm min-w-0">
          <div class="fw-semibold text-truncate">{{ m.author_name }}</div>
          <div class="small text-body-secondary">
            <span :title="fullDate(m.created_at)">{{ timeAgo(m.created_at, now) }}</span>
            · <span :title="'Expires ' + fullDate(m.expires_at)"><i class="bi bi-hourglass-split"></i> {{ timeLeft(m.expires_at, now) }}</span>
            <span v-if="m.encrypted"> · <i class="bi bi-lock-fill" title="Encrypted"></i></span>
          </div>
        </div>
      </header>

      <div v-if="locked" class="text-body-secondary fst-italic py-2">
        <i class="bi bi-lock"></i> Encrypted message.
        <span v-if="!cryptoAvailable()">Decrypting needs HTTPS.</span>
      </div>
      <div v-else ref="bodyEl" class="msg-body" :class="{ collapsed: tall && !expanded }" @click="onBodyClick" v-html="html"></div>

      <div v-if="locked && m.files?.length" class="small text-body-secondary mt-1">
        <i class="bi bi-paperclip"></i> {{ m.files.length }} encrypted attachment{{ m.files.length === 1 ? '' : 's' }}
      </div>
      <ul v-if="extraFiles.length" class="list-unstyled small mt-2 mb-0">
        <li v-for="f in extraFiles" :key="f.id" class="attachment">
          <i class="bi bi-paperclip"></i>
          <a v-if="f.encrypted" href="#" @click.prevent="downloadEncrypted(f.id, f.name)">{{ f.name }}</a>
          <a v-else :href="fileUrl(topic, f.id) + '?download=1'">{{ f.name }}</a>
          <span class="text-body-secondary"> ({{ fileSize(f.size) }})</span>
        </li>
      </ul>
    </div>
    <footer class="card-footer bg-transparent border-0 pt-0 d-flex flex-wrap gap-1">
      <button v-if="tall && !locked" type="button" class="btn btn-sm btn-link px-1" @click="expanded = !expanded">
        {{ expanded ? 'Show less' : 'Show more' }}
      </button>
      <span class="flex-grow-1"></span>
      <button v-if="locked" type="button" class="btn btn-sm btn-outline-primary" :disabled="!cryptoAvailable()"
        @click="askPass = true">
        <i class="bi bi-unlock"></i> Decrypt
      </button>
      <template v-else>
        <button type="button" class="btn btn-sm btn-outline-secondary" title="Copy with formatting" @click="copyFormatted">
          <i class="bi bi-clipboard"></i> Copy
        </button>
        <button type="button" class="btn btn-sm btn-outline-secondary" title="Copy the Markdown source" @click="copyMarkdown">
          <i class="bi bi-markdown"></i><span class="d-none d-sm-inline"> Markdown</span>
        </button>
      </template>
      <button v-if="canDelete" type="button" class="btn btn-sm btn-outline-danger" title="Delete" aria-label="Delete"
        @click="remove">
        <i class="bi bi-trash"></i>
      </button>
    </footer>
    <PassphraseDialog v-if="askPass" title="Decrypt message" :error="passError" :busy="passBusy"
      @submit="submitPass" @close="askPass = false" />
  </article>
</template>
