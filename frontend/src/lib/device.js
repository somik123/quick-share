// What this browser remembers (localStorage): a random device id (keeps your avatar the same),
// your name, recent topics, the delete tokens of messages you posted, and a few preferences.

const get = (key, fallback) => {
  try {
    const v = localStorage.getItem(key)
    return v === null ? fallback : JSON.parse(v)
  } catch {
    return fallback
  }
}
const set = (key, value) => {
  try {
    localStorage.setItem(key, JSON.stringify(value))
  } catch {
    // storage full or blocked: not worth failing over
  }
}

export function deviceId() {
  let id = get('qs.device', '')
  if (!/^[A-Za-z0-9_-]{8,64}$/.test(id)) {
    const bytes = crypto.getRandomValues(new Uint8Array(16))
    id = Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
    set('qs.device', id)
  }
  return id
}

export const getName = () => get('qs.name', '')
export const setName = (name) => set('qs.name', name)

export const getPref = (key, fallback) => get(`qs.pref.${key}`, fallback)
export const setPref = (key, value) => set(`qs.pref.${key}`, value)

// Recent topics, newest first.
export function recentTopics() {
  const list = get('qs.recent', [])
  return Array.isArray(list) ? list.filter((t) => t && typeof t.name === 'string') : []
}

export function rememberTopic(name, isProtected) {
  const list = recentTopics().filter((t) => t.name !== name)
  list.unshift({ name, protected: !!isProtected, at: Date.now() })
  set('qs.recent', list.slice(0, 30))
}

export function forgetTopic(name) {
  set('qs.recent', recentTopics().filter((t) => t.name !== name))
  try {
    localStorage.removeItem(`qs.tok.${name}`)
  } catch {
    // ignore
  }
}

// Delete tokens of messages posted from this browser, per topic.
export function deleteToken(topic, id) {
  return get(`qs.tok.${topic}`, {})[id] || ''
}

export function saveDeleteToken(topic, id, token) {
  const tokens = get(`qs.tok.${topic}`, {})
  tokens[id] = token
  const ids = Object.keys(tokens).map(Number).sort((a, b) => a - b)
  for (const old of ids.slice(0, Math.max(0, ids.length - 500))) delete tokens[old]
  set(`qs.tok.${topic}`, tokens)
}
