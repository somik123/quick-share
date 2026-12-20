import { ref } from 'vue'

// Current time in Unix seconds, updated every 30 s, so "5 mins ago" and expiry labels stay fresh.
export const now = ref(Date.now() / 1000)
setInterval(() => (now.value = Date.now() / 1000), 30000)
