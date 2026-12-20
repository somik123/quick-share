import { ref } from 'vue'

// One short notice at the bottom of the screen ("Copied", errors from background actions).
export const toast = ref(null) // { text, kind }
let timer = null

export function showToast(text, kind = 'success') {
  toast.value = { text, kind }
  clearTimeout(timer)
  timer = setTimeout(() => (toast.value = null), 2200)
}
