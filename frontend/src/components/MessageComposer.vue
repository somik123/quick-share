<script setup>
import { ref, computed, nextTick, onBeforeUnmount, watch } from 'vue'
import RichEditor from './RichEditor.vue'
import PassphraseDialog from './PassphraseDialog.vue'
import { config } from '../lib/config.js'
import { api, topicPath, uploadFile, fileUrl } from '../lib/api.js'
import { deviceId, getName, setName, getPref, setPref, saveDeleteToken } from '../lib/device.js'
import { expiryLabel, fileSize } from '../lib/format.js'
import { cryptoAvailable, newContext, encryptText, encryptBytes } from '../lib/crypto.js'
import { rememberPassphrase } from '../lib/secrets.js'
import { isImageFile, shrinkImage } from '../lib/images.js'
import { showToast } from '../lib/toast.js'

const props = defineProps({ topic: { type: String, required: true } })
const emit = defineEmits(['posted'])

const mode = ref(getPref('mode', 'rich') === 'text' ? 'text' : 'rich')
const text = ref('')
const textarea = ref(null)
const rich = ref(null)
const name = ref(getName())
const expiry = ref(getPref('expiry', 0))
const attachments = ref([]) // { key, id, name, size, isImage, encrypted, progress, error, localUrl }
const encrypt = ref(false)
const askPass = ref(false)
const posting = ref(false)
const error = ref('')
const fileInput = ref(null)
const imageInput = ref(null)
let encCtx = null
let keySeq = 0

watch(
  () => config.expiry_choices,
  (choices) => {
    if (!choices.includes(expiry.value)) expiry.value = config.expiry_default
  },
  { immediate: true },
)

const uploading = computed(() => attachments.value.some((a) => !a.id && !a.error))
const canEncrypt = cryptoAvailable()

function currentMarkdown() {
  if (mode.value === 'text') return text.value
  const urlToId = {}
  for (const a of attachments.value) if (a.localUrl && a.id) urlToId[a.localUrl] = a.id
  return rich.value?.getMarkdown(urlToId) || ''
}

function localMap() {
  const map = {}
  for (const a of attachments.value) if (a.localUrl && a.id) map[a.id] = a.localUrl
  return map
}

async function switchMode(next) {
  if (next === mode.value) return
  if (next === 'text') {
    text.value = currentMarkdown()
    mode.value = 'text'
  } else {
    const md = text.value
    mode.value = 'rich'
    await nextTick()
    rich.value?.setMarkdown(md, localMap())
  }
  setPref('mode', mode.value)
}

// --- text mode helpers ---
function insertAtCursor(snippet) {
  const ta = textarea.value
  if (!ta) {
    text.value += snippet
    return
  }
  const start = ta.selectionStart
  const end = ta.selectionEnd
  text.value = text.value.slice(0, start) + snippet + text.value.slice(end)
  nextTick(() => {
    ta.focus()
    ta.selectionStart = ta.selectionEnd = start + snippet.length
  })
}

function wrap(before, after = before, placeholder = 'text') {
  const ta = textarea.value
  const start = ta.selectionStart
  const end = ta.selectionEnd
  const selected = text.value.slice(start, end) || placeholder
  text.value = text.value.slice(0, start) + before + selected + after + text.value.slice(end)
  nextTick(() => {
    ta.focus()
    ta.selectionStart = start + before.length
    ta.selectionEnd = start + before.length + selected.length
  })
}

function prefixLines(prefix) {
  const ta = textarea.value
  const start = text.value.lastIndexOf('\n', ta.selectionStart - 1) + 1
  const end = ta.selectionEnd
  const block = text.value.slice(start, end) || 'text'
  const out = block
    .split('\n')
    .map((l, i) => (typeof prefix === 'function' ? prefix(i) : prefix) + l)
    .join('\n')
  text.value = text.value.slice(0, start) + out + text.value.slice(end)
  nextTick(() => ta.focus())
}

function textLink() {
  const url = window.prompt('Link address (https://…)', 'https://')
  if (url && /^(https?:\/\/|mailto:)/i.test(url.trim())) wrap('[', `](${url.trim()})`, 'link text')
}

// --- attachments ---
function pick(kind) {
  ;(kind === 'image' ? imageInput : fileInput).value.click()
}

function onPicked(e, kind) {
  addFiles(Array.from(e.target.files || []), kind)
  e.target.value = ''
}

function addFiles(files, kind) {
  for (const file of files) {
    if (attachments.value.length >= config.max_files_per_message) {
      showToast(`At most ${config.max_files_per_message} files per message.`, 'error')
      break
    }
    if (file.size > config.max_file_mb * 1024 * 1024) {
      showToast(`${file.name} is larger than ${config.max_file_mb} MB.`, 'error')
      continue
    }
    const asImage = kind === 'image' || (kind === 'auto' && isImageFile(file))
    upload(file, asImage)
  }
}

function insertReference(att) {
  const label = att.name.replace(/[[\]]/g, '')
  if (mode.value === 'text') {
    const md = att.isImage ? `![${label}](qs-file:${att.id})` : `[${label}](qs-file:${att.id})`
    insertAtCursor((text.value && !text.value.endsWith('\n') ? '\n' : '') + md + '\n')
  } else if (att.isImage && att.localUrl) {
    rich.value?.insertImage(att.localUrl, label)
  } else {
    rich.value?.insertLink(fileUrl(props.topic, att.id), label)
  }
}

async function upload(file, asImage) {
  const att = { key: ++keySeq, id: '', name: file.name, size: file.size, isImage: asImage, encrypted: encrypt.value,
    progress: 0, error: '', localUrl: '' }
  attachments.value.push(att)
  const a = attachments.value[attachments.value.length - 1] // reactive proxy
  try {
    let blob = file
    let fields = { kind: asImage ? 'image' : 'file' }
    let sendName = file.name
    if (a.encrypted) {
      if (asImage && config.image_resize) blob = await shrinkImage(file, config.image_max_px, config.image_jpeg_quality / 100)
      const bytes = await encryptBytes(encCtx, new Uint8Array(await blob.arrayBuffer()))
      fields = { kind: 'file', encrypted: '1', image: asImage ? '1' : '0' }
      a.name = blob.name || file.name
      blob = new Blob([bytes], { type: 'application/octet-stream' })
      sendName = 'file.enc' // the real name only appears inside the encrypted message
    }
    if (asImage) a.localUrl = URL.createObjectURL(file) // preview in the editor; mapped back to qs-file: on post
    const data = await uploadFile(props.topic, blob, sendName, fields, (p) => (a.progress = p))
    a.id = data.id
    a.size = data.size
    if (!a.encrypted) {
      a.name = data.name
      a.isImage = data.is_image && asImage
    }
    insertReference(a)
  } catch (e) {
    a.error = e.message || 'Upload failed'
  }
}

function removeAttachment(att) {
  attachments.value = attachments.value.filter((a) => a.key !== att.key)
  if (att.localUrl) URL.revokeObjectURL(att.localUrl)
  if (!att.id) return
  const ref = new RegExp(`!?\\[[^\\]]*\\]\\(qs-file:${att.id}\\)\\n?`, 'g')
  if (mode.value === 'text') {
    text.value = text.value.replace(ref, '')
  } else {
    const md = currentMarkdown().replace(ref, '')
    rich.value?.setMarkdown(md, localMap())
  }
}

// --- encryption ---
function toggleEncrypt() {
  if (encrypt.value) {
    if (attachments.value.some((a) => a.encrypted)) {
      showToast('Remove the encrypted attachments first.', 'error')
      return
    }
    encrypt.value = false
    encCtx = null
    return
  }
  if (attachments.value.length) {
    showToast('Turn on encryption before attaching files (remove them first).', 'error')
    return
  }
  askPass.value = true
}

async function onPassphrase(pass) {
  encCtx = await newContext(pass, config.pbkdf2_iterations)
  rememberPassphrase(props.topic, pass)
  encrypt.value = true
  askPass.value = false
}

// --- posting ---
function reset() {
  text.value = ''
  rich.value?.clear()
  for (const a of attachments.value) if (a.localUrl) URL.revokeObjectURL(a.localUrl)
  attachments.value = []
  encrypt.value = false // encryption is chosen per message
  encCtx = null
  error.value = ''
}

async function post() {
  if (posting.value) return
  error.value = ''
  if (uploading.value) {
    error.value = 'Wait for the uploads to finish.'
    return
  }
  const md = currentMarkdown().trim()
  const ids = attachments.value.filter((a) => a.id).map((a) => a.id)
  if (!md && !ids.length) {
    error.value = 'Write something or attach a file.'
    return
  }
  posting.value = true
  try {
    const body = encrypt.value ? await encryptText(encCtx, md) : md
    if (body.length > config.message_max_chars) {
      error.value = `The message is too long (${body.length} of ${config.message_max_chars} characters${encrypt.value ? ', after encryption' : ''}).`
      return
    }
    const { data } = await api.post(`${topicPath(props.topic)}/messages`, {
      body,
      encrypted: encrypt.value,
      author_name: name.value.trim(),
      expiry_minutes: expiry.value,
      file_ids: ids,
      device_id: deviceId(),
    })
    saveDeleteToken(props.topic, data.message.id, data.delete_token)
    setName(name.value.trim())
    setPref('expiry', expiry.value)
    emit('posted', data.message)
    reset()
  } catch (e) {
    error.value = e.message
  } finally {
    posting.value = false
  }
}

function onTextKey(e) {
  if (e.key === 'Enter' && (e.ctrlKey || e.metaKey)) {
    e.preventDefault()
    post()
  }
}

function onTextPaste(e) {
  const files = Array.from(e.clipboardData?.files || [])
  if (files.length) {
    e.preventDefault()
    addFiles(files, 'auto')
  }
}

onBeforeUnmount(() => attachments.value.forEach((a) => a.localUrl && URL.revokeObjectURL(a.localUrl)))
</script>

<template>
  <section class="composer" aria-label="New message">
    <div class="d-flex flex-wrap align-items-center gap-2 mb-2">
      <div class="btn-group btn-group-sm" role="group" aria-label="Editor mode">
        <button type="button" class="btn" :class="mode === 'rich' ? 'btn-secondary' : 'btn-outline-secondary'"
          title="Formatted: what you see is what you get" @click="switchMode('rich')">
          <i class="bi bi-fonts"></i> Rich
        </button>
        <button type="button" class="btn" :class="mode === 'text' ? 'btn-secondary' : 'btn-outline-secondary'"
          title="Plain text: type Markdown yourself" @click="switchMode('text')">
          <i class="bi bi-markdown"></i> Text
        </button>
      </div>
      <span class="flex-grow-1"></span>
      <button type="button" class="btn btn-sm btn-outline-secondary" title="Attach a picture" @click="pick('image')">
        <i class="bi bi-image"></i><span class="d-none d-md-inline"> Picture</span>
      </button>
      <button type="button" class="btn btn-sm btn-outline-secondary" title="Attach a file" @click="pick('file')">
        <i class="bi bi-paperclip"></i><span class="d-none d-md-inline"> File</span>
      </button>
      <button type="button" class="btn btn-sm" :class="encrypt ? 'btn-warning' : 'btn-outline-secondary'"
        :disabled="!canEncrypt" :title="canEncrypt ? 'Encrypt this message with a passphrase' : 'Encryption needs HTTPS'"
        @click="toggleEncrypt">
        <i class="bi" :class="encrypt ? 'bi-lock-fill' : 'bi-unlock'"></i>
        <span class="d-none d-md-inline"> {{ encrypt ? 'Encrypted' : 'Encrypt' }}</span>
      </button>
      <input ref="imageInput" type="file" accept="image/png,image/jpeg,image/gif,image/webp" multiple hidden
        @change="onPicked($event, 'image')" />
      <input ref="fileInput" type="file" multiple hidden @change="onPicked($event, 'file')" />
    </div>

    <RichEditor v-if="mode === 'rich'" ref="rich" :topic="topic"
      placeholder="Paste or write here… (Ctrl+Enter to post)" @paste-files="addFiles($event, 'auto')" @submit="post" />
    <div v-else>
      <div class="toolbar btn-toolbar gap-1 mb-1" role="toolbar" aria-label="Markdown">
        <div class="btn-group btn-group-sm">
          <button type="button" class="btn btn-outline-secondary" title="Bold" aria-label="Bold" @click="wrap('**')"><i class="bi bi-type-bold"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Italic" aria-label="Italic" @click="wrap('*')"><i class="bi bi-type-italic"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Underline" aria-label="Underline" @click="wrap('<u>', '</u>')"><i class="bi bi-type-underline"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Strikethrough" aria-label="Strikethrough" @click="wrap('~~')"><i class="bi bi-type-strikethrough"></i></button>
        </div>
        <div class="btn-group btn-group-sm">
          <button type="button" class="btn btn-outline-secondary" title="Inline code" aria-label="Inline code" @click="wrap('`')"><i class="bi bi-code"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Code block" aria-label="Code block" @click="wrap('\n```\n', '\n```\n', 'code')"><i class="bi bi-code-square"></i></button>
        </div>
        <div class="btn-group btn-group-sm">
          <button type="button" class="btn btn-outline-secondary" title="Heading" aria-label="Heading" @click="prefixLines('## ')"><i class="bi bi-type-h2"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Bullet list" aria-label="Bullet list" @click="prefixLines('- ')"><i class="bi bi-list-ul"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Numbered list" aria-label="Numbered list" @click="prefixLines((i) => `${i + 1}. `)"><i class="bi bi-list-ol"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Quote" aria-label="Quote" @click="prefixLines('> ')"><i class="bi bi-quote"></i></button>
          <button type="button" class="btn btn-outline-secondary" title="Link" aria-label="Link" @click="textLink"><i class="bi bi-link-45deg"></i></button>
        </div>
      </div>
      <textarea ref="textarea" v-model="text" class="form-control" spellcheck="false"
        placeholder="Write Markdown here… **bold**, *italic*, ```code``` (Ctrl+Enter to post)" aria-label="Message (Markdown)"
        @keydown="onTextKey" @paste="onTextPaste"></textarea>
    </div>

    <ul v-if="attachments.length" class="list-unstyled d-flex flex-wrap gap-2 mt-2 mb-0">
      <li v-for="a in attachments" :key="a.key" class="attachment border rounded px-2 py-1 d-flex align-items-center gap-2">
        <i class="bi" :class="a.isImage ? 'bi-image' : 'bi-file-earmark'"></i>
        <span class="text-truncate" style="max-width: 14rem">{{ a.name }}</span>
        <i v-if="a.encrypted" class="bi bi-lock-fill text-warning" title="Encrypted"></i>
        <span v-if="a.error" class="text-danger">{{ a.error }}</span>
        <span v-else-if="!a.id" class="text-body-secondary">{{ Math.round(a.progress * 100) }}%</span>
        <span v-else class="text-body-secondary">{{ fileSize(a.size) }}</span>
        <button type="button" class="btn-close btn-sm" :aria-label="'Remove ' + a.name" @click="removeAttachment(a)"></button>
      </li>
    </ul>

    <div class="d-flex flex-wrap align-items-center gap-2 mt-2">
      <input v-model="name" class="form-control form-control-sm" style="max-width: 11rem" :maxlength="config.author_name_max"
        placeholder="Your name (optional)" aria-label="Your name" />
      <select v-model.number="expiry" class="form-select form-select-sm w-auto" aria-label="Delete after" title="Delete after">
        <option v-for="m in config.expiry_choices" :key="m" :value="m">{{ expiryLabel(m) }}</option>
      </select>
      <span class="flex-grow-1"></span>
      <span v-if="error" class="small text-danger">{{ error }}</span>
      <button type="button" class="btn btn-primary btn-sm px-3" :disabled="posting || uploading" @click="post">
        <span v-if="posting" class="spinner-border spinner-border-sm me-1"></span>
        <i v-else class="bi bi-send"></i> Post
      </button>
    </div>

    <PassphraseDialog v-if="askPass" title="Encrypt this message" confirm @submit="onPassphrase" @close="askPass = false" />
  </section>
</template>
