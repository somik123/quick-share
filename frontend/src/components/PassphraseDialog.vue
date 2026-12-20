<script setup>
import { ref, computed, nextTick, onMounted } from 'vue'
import ModalDialog from './ModalDialog.vue'

// confirm=true asks twice (when choosing a passphrase to encrypt with).
const props = defineProps({
  title: { type: String, default: 'Passphrase' },
  confirm: { type: Boolean, default: false },
  error: { type: String, default: '' },
  busy: { type: Boolean, default: false },
})
const emit = defineEmits(['submit', 'close'])

const pass = ref('')
const again = ref('')
const show = ref(false)
const input = ref(null)
const mismatch = computed(() => props.confirm && again.value !== '' && pass.value !== again.value)
const canSubmit = computed(() => pass.value.length > 0 && (!props.confirm || pass.value === again.value) && !props.busy)

onMounted(async () => {
  await nextTick()
  input.value?.focus()
})

function submit() {
  if (canSubmit.value) emit('submit', pass.value)
}
</script>

<template>
  <ModalDialog :title="title" @close="emit('close')">
    <form @submit.prevent="submit">
      <p v-if="confirm" class="small text-body-secondary">
        The passphrase never leaves this browser. Anyone who should read the message needs it, so share it some
        other way. It can’t be recovered.
      </p>
      <div class="input-group mb-2">
        <input ref="input" v-model="pass" :type="show ? 'text' : 'password'" class="form-control"
          autocomplete="off" placeholder="Passphrase" aria-label="Passphrase" />
        <button type="button" class="btn btn-outline-secondary" :aria-label="show ? 'Hide' : 'Show'" @click="show = !show">
          <i class="bi" :class="show ? 'bi-eye-slash' : 'bi-eye'"></i>
        </button>
      </div>
      <input v-if="confirm" v-model="again" :type="show ? 'text' : 'password'" class="form-control mb-2"
        :class="{ 'is-invalid': mismatch }" autocomplete="off" placeholder="Same passphrase again"
        aria-label="Repeat passphrase" />
      <div v-if="mismatch" class="small text-danger mb-2">The two don’t match.</div>
      <div v-if="error" class="small text-danger mb-2">{{ error }}</div>
      <div class="d-flex justify-content-end gap-2">
        <button type="button" class="btn btn-outline-secondary" @click="emit('close')">Cancel</button>
        <button type="submit" class="btn btn-primary" :disabled="!canSubmit">
          <span v-if="busy" class="spinner-border spinner-border-sm me-1"></span>OK
        </button>
      </div>
    </form>
  </ModalDialog>
</template>
