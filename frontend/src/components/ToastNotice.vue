<script setup>
import { toast } from '../lib/toast.js'
</script>

<template>
  <Teleport to="body">
    <div v-if="toast" class="toast-copied alert py-2 px-3 shadow-sm"
      :class="toast.kind === 'error' ? 'alert-danger' : 'alert-success'" role="status">
      {{ toast.text }}
    </div>
  </Teleport>
</template>
