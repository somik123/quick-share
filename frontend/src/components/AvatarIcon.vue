<script setup>
import { computed } from 'vue'
import { identicon } from '../lib/identicon.js'

const props = defineProps({ seed: { type: String, default: '' }, size: { type: Number, default: 36 } })
const icon = computed(() => identicon(props.seed))
</script>

<template>
  <svg class="avatar" :width="size" :height="size" viewBox="-0.5 -0.5 6 6" aria-hidden="true">
    <rect v-for="(c, i) in icon.cells" :key="i" :x="c.x" :y="c.y" width="1" height="1" :fill="icon.color" />
  </svg>
</template>
