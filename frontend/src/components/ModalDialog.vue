<script setup>
import { onMounted, onBeforeUnmount } from 'vue'

defineProps({ title: { type: String, required: true } })
const emit = defineEmits(['close'])

const onKey = (e) => {
  if (e.key === 'Escape') emit('close')
}
onMounted(() => document.addEventListener('keydown', onKey))
onBeforeUnmount(() => document.removeEventListener('keydown', onKey))
</script>

<template>
  <Teleport to="body">
    <div class="qs-modal-backdrop" @mousedown.self="emit('close')">
      <div class="qs-modal card shadow" role="dialog" aria-modal="true" :aria-label="title">
        <div class="card-header d-flex justify-content-between align-items-center">
          <span class="fw-semibold">{{ title }}</span>
          <button type="button" class="btn-close" aria-label="Close" @click="emit('close')"></button>
        </div>
        <div class="card-body">
          <slot />
        </div>
      </div>
    </div>
  </Teleport>
</template>
