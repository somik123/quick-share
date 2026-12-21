import { ref } from 'vue'

// Passphrases typed on this page, per topic, kept in memory only (gone when the tab closes), so
// new and older encrypted messages can be decrypted without typing the passphrase again.
const byTopic = new Map()

// Goes up whenever a passphrase is added; locked messages watch it and try again.
export const passphraseVersion = ref(0)

export function passphrases(topic) {
  return byTopic.get(topic) || []
}

export function rememberPassphrase(topic, pass) {
  const list = passphrases(topic)
  if (list[0] === pass) return
  byTopic.set(topic, [pass, ...list.filter((p) => p !== pass)].slice(0, 10))
  passphraseVersion.value++
}
