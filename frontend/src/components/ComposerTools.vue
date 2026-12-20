<script setup>
// The composer's own toolbar buttons, shown after the formatting buttons in both editor modes:
// attach picture / file and encrypt, then (right-aligned) the rich / Markdown mode switch.
defineProps({
  mode: { type: String, required: true },
  encrypt: { type: Boolean, default: false },
  canEncrypt: { type: Boolean, default: true },
})
const emit = defineEmits(['mode', 'pick', 'encrypt'])
</script>

<template>
  <div class="btn-group btn-group-sm" role="group" aria-label="Attach and encrypt">
    <button type="button" class="btn btn-outline-secondary" title="Attach a picture" aria-label="Attach a picture"
      @click="emit('pick', 'image')"><i class="bi bi-image"></i></button>
    <button type="button" class="btn btn-outline-secondary" title="Attach a file" aria-label="Attach a file"
      @click="emit('pick', 'file')"><i class="bi bi-paperclip"></i></button>
    <button type="button" class="btn" :class="encrypt ? 'btn-warning' : 'btn-outline-secondary'" :disabled="!canEncrypt"
      :title="!canEncrypt ? 'Encryption needs HTTPS' : encrypt ? 'Encrypted: click to turn off' : 'Encrypt this message with a passphrase'"
      :aria-label="encrypt ? 'Turn off encryption' : 'Encrypt'" :aria-pressed="encrypt" @click="emit('encrypt')">
      <i class="bi" :class="encrypt ? 'bi-lock-fill' : 'bi-unlock'"></i>
    </button>
  </div>
  <div class="btn-group btn-group-sm ms-auto" role="group" aria-label="Editor mode">
    <button type="button" class="btn" :class="mode === 'rich' ? 'btn-secondary' : 'btn-outline-secondary'"
      title="Formatted editor (what you see is what you get)" aria-label="Formatted editor" :aria-pressed="mode === 'rich'"
      @click="emit('mode', 'rich')"><i class="bi bi-type"></i></button>
    <button type="button" class="btn" :class="mode === 'text' ? 'btn-secondary' : 'btn-outline-secondary'"
      title="Markdown text (type the Markdown yourself)" aria-label="Markdown text" :aria-pressed="mode === 'text'"
      @click="emit('mode', 'text')"><i class="bi bi-markdown"></i></button>
  </div>
</template>
