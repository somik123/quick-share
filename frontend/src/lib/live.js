// Live updates for an open topic.
//
// While the page is visible: one EventSource (server-sent events). The server only sends short
// notes ("new", "deleted", "changed", "closed"); the page then fetches what changed.
// Hidden tab: the connection is closed; when the tab comes back, one catch-up and a reconnect.
// If SSE keeps failing (e.g. a proxy blocks it), it falls back to a cheap check every N seconds.

import { topicPath } from './api.js'

export class TopicLive {
  constructor(topic, handlers, { pollSeconds = 30 } = {}) {
    this.topic = topic
    this.h = handlers // { onHello(id), onNew(id), onDeleted(ids), onChanged(), onClosed(), onPoll() }
    this.pollMs = pollSeconds * 1000
    this.es = null
    this.failures = 0
    this.polling = false
    this.timer = null
    this.stopped = true
    this.onVisibility = () => this.visibilityChanged()
  }

  start() {
    this.stopped = false
    document.addEventListener('visibilitychange', this.onVisibility)
    if (!document.hidden) this.connect()
  }

  stop() {
    this.stopped = true
    document.removeEventListener('visibilitychange', this.onVisibility)
    this.disconnect()
  }

  disconnect() {
    if (this.es) {
      this.es.close()
      this.es = null
    }
    clearInterval(this.timer)
    this.timer = null
  }

  connect() {
    this.disconnect()
    if (this.polling || typeof EventSource === 'undefined') {
      this.startPolling()
      return
    }
    const es = new EventSource(`${topicPath(this.topic)}/events`)
    this.es = es
    const data = (e) => {
      try {
        return JSON.parse(e.data)
      } catch {
        return {}
      }
    }
    es.addEventListener('hello', (e) => {
      this.failures = 0
      this.h.onHello?.(data(e).id || 0)
    })
    es.addEventListener('new', (e) => this.h.onNew?.(data(e).id || 0))
    es.addEventListener('deleted', (e) => this.h.onDeleted?.(data(e).ids || []))
    es.addEventListener('changed', () => this.h.onChanged?.())
    es.addEventListener('closed', () => {
      this.disconnect()
      this.h.onClosed?.()
    })
    es.onerror = () => {
      // EventSource retries dropped connections by itself, but gives up after an error status
      // (e.g. 403). After three failures in a row, switch to polling (which reports access errors).
      this.failures++
      if (this.failures >= 3) {
        this.polling = true
        this.connect()
        return
      }
      if (es.readyState === EventSource.CLOSED) {
        this.es = null
        setTimeout(() => {
          if (!this.stopped && !document.hidden && !this.es) this.connect()
        }, 5000)
      }
    }
  }

  startPolling() {
    this.h.onPoll?.()
    this.timer = setInterval(() => this.h.onPoll?.(), this.pollMs)
  }

  visibilityChanged() {
    if (this.stopped) return
    if (document.hidden) {
      this.disconnect()
    } else {
      this.h.onPoll?.() // catch up on what was missed
      this.connect()
    }
  }
}
