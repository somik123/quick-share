import { ref } from 'vue'
import { getPref, setPref } from './device.js'

// "auto" follows the system; "light" / "dark" are fixed. Bootstrap reads data-bs-theme.
export const themeChoice = ref(getPref('theme', 'auto'))

const media = window.matchMedia?.('(prefers-color-scheme: dark)')

export function applyTheme() {
  const dark = themeChoice.value === 'dark' || (themeChoice.value === 'auto' && media?.matches)
  document.documentElement.setAttribute('data-bs-theme', dark ? 'dark' : 'light')
}

media?.addEventListener?.('change', applyTheme)

export function cycleTheme() {
  themeChoice.value = { auto: 'light', light: 'dark', dark: 'auto' }[themeChoice.value] || 'auto'
  setPref('theme', themeChoice.value)
  applyTheme()
}
