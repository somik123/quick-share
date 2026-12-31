<script setup>
// Settings page: page settings are edited here and apply as soon as they are saved; compose
// settings (docker-compose.yml) are listed read-only at the end.
import { ref, computed, onMounted } from 'vue'
import { adminGet, adminSend } from '../../lib/admin.js'
import { loadConfig } from '../../lib/config.js'
import { showToast } from '../../lib/toast.js'

const settings = ref([])
const edits = ref({}) // name → typed value (only fields the admin touched)
const errors = ref({}) // name → problem from the server
const filter = ref('')
const busy = ref(false)

async function load() {
  settings.value = (await adminGet('/api/admin/settings').catch(() => ({ settings: [] }))).settings
}
onMounted(load)

const matches = (s) => {
  const q = filter.value.trim().toLowerCase()
  return !q || s.name.toLowerCase().includes(q) || s.help.toLowerCase().includes(q) || s.group.toLowerCase().includes(q)
}

// Page settings grouped, in the server's order.
const groups = computed(() => {
  const out = []
  for (const s of settings.value) {
    if (!s.editable || !matches(s)) continue
    let g = out.find((x) => x.name === s.group)
    if (!g) out.push((g = { name: s.group, items: [] }))
    g.items.push(s)
  }
  return out
})
const composeSettings = computed(() => settings.value.filter((s) => !s.editable && matches(s)))

const value = (s) => (s.name in edits.value ? edits.value[s.name] : s.value)
const changedNames = computed(() =>
  Object.keys(edits.value).filter((n) => edits.value[n] !== settings.value.find((s) => s.name === n)?.value))

function set(s, v) {
  edits.value = { ...edits.value, [s.name]: String(v) }
  if (errors.value[s.name]) {
    const { [s.name]: _, ...rest } = errors.value
    errors.value = rest
  }
}

function discard() {
  edits.value = {}
  errors.value = {}
}

async function save() {
  const values = {}
  for (const n of changedNames.value) values[n] = edits.value[n]
  if (!Object.keys(values).length) return
  busy.value = true
  errors.value = {}
  try {
    const res = await adminSend('PUT', '/api/admin/settings', { values }, { quiet: true })
    settings.value = res.settings
    edits.value = {}
    loadConfig()
    showToast(res.changed?.length ? `Saved ${res.changed.length} setting${res.changed.length > 1 ? 's' : ''}. Applied now.` : 'Nothing changed.')
  } catch (e) {
    if (e.status === 400 && e.code === 'invalid') {
      errors.value = e.data?.fields || {}
      showToast('Some values aren’t valid; nothing was saved.', 'error')
    } else {
      showToast(e.message, 'error')
    }
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="settings-page">
    <div class="d-flex flex-wrap align-items-center gap-2 mb-3">
      <p class="small text-body-secondary mb-0 flex-grow-1">
        Changes apply as soon as you save them. An empty box goes back to the default.
      </p>
      <input v-model="filter" type="search" class="form-control form-control-sm" style="max-width: 14rem"
        placeholder="Find a setting" aria-label="Find a setting" />
    </div>

    <section v-for="g in groups" :key="g.name" class="mb-4">
      <h2 class="h6 border-bottom pb-1">{{ g.name }}</h2>
      <div v-for="s in g.items" :key="s.name" class="row g-2 align-items-start py-2 setting-row">
        <div class="col-md-6">
          <label :for="'set-' + s.name" class="font-monospace small fw-semibold">{{ s.name }}</label>
          <span v-if="s.saved" class="badge text-bg-info ms-1" title="Saved on this page">changed</span>
          <div class="small text-body-secondary">{{ s.help }}</div>
        </div>
        <div class="col-md-6">
          <div v-if="s.type === 'bool'" class="form-check form-switch">
            <input :id="'set-' + s.name" class="form-check-input" type="checkbox" role="switch"
              :checked="value(s) === 'true'" @change="set(s, $event.target.checked)" />
            <label class="form-check-label small" :for="'set-' + s.name">{{ value(s) === 'true' ? 'On' : 'Off' }}</label>
          </div>
          <input v-else :id="'set-' + s.name" :type="s.type === 'number' ? 'number' : 'text'"
            class="form-control form-control-sm font-monospace" :class="{ 'is-invalid': errors[s.name] }"
            :value="value(s)" :placeholder="s.default" @input="set(s, $event.target.value)" />
          <div v-if="errors[s.name]" class="invalid-feedback d-block">{{ errors[s.name] }}</div>
          <div class="small text-body-secondary">
            Default: <code>{{ s.default === '' ? '(empty)' : s.default }}</code>
            <button v-if="value(s) !== s.default" type="button" class="btn btn-link btn-sm p-0 ms-1 align-baseline"
              @click="set(s, s.default)">use default</button>
          </div>
        </div>
      </div>
    </section>

    <section class="mb-5">
      <h2 class="h6 border-bottom pb-1">Set in docker-compose.yml</h2>
      <p class="small text-body-secondary">These change only in <code>docker-compose.yml</code> (then run <code>docker compose up -d</code>).</p>
      <table class="table table-sm">
        <tbody>
          <tr v-for="s in composeSettings" :key="s.name">
            <td class="font-monospace small">{{ s.name }}</td>
            <td class="font-monospace small text-break">{{ s.value === '' ? '(empty)' : s.value }}</td>
          </tr>
        </tbody>
      </table>
    </section>

    <div v-if="changedNames.length" class="settings-savebar shadow border rounded p-2 d-flex align-items-center gap-2">
      <span class="small flex-grow-1">{{ changedNames.length }} unsaved change{{ changedNames.length > 1 ? 's' : '' }}</span>
      <button type="button" class="btn btn-sm btn-outline-secondary" :disabled="busy" @click="discard">Discard</button>
      <button type="button" class="btn btn-sm btn-primary" :disabled="busy" @click="save">
        <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>Save
      </button>
    </div>
  </div>
</template>

<style scoped>
.setting-row + .setting-row {
  border-top: 1px solid var(--bs-border-color-translucent);
}
.settings-savebar {
  position: sticky;
  bottom: 0.75rem;
  background: var(--bs-body-bg);
  z-index: 5;
}
</style>
