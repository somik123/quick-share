// Small fetch wrapper for the backend API. Every request carries X-Requested-With, which the
// backend requires for anything that changes state (CSRF protection).

export class ApiError extends Error {
  constructor(status, code, message, retryAfter, data) {
    super(message)
    this.status = status
    this.code = code
    this.retryAfter = retryAfter
    this.data = data // the error response's JSON (e.g. per-field problems), if any
  }
}

async function request(method, path, { json, headers, signal } = {}) {
  const h = { 'X-Requested-With': 'quick-share', ...headers }
  let body
  if (json !== undefined) {
    h['Content-Type'] = 'application/json'
    body = JSON.stringify(json)
  }
  let res
  try {
    res = await fetch(path, { method, headers: h, body, credentials: 'same-origin', signal })
  } catch (err) {
    if (err.name === 'AbortError') throw err
    throw new ApiError(0, 'network', 'Can’t reach the server. Check your connection.')
  }
  if (res.status === 204 || res.status === 304) return { status: res.status, data: null, headers: res.headers }
  const type = res.headers.get('Content-Type') || ''
  const data = type.includes('application/json') ? await res.json().catch(() => null) : null
  if (!res.ok) {
    throw new ApiError(res.status, data?.error || `http_${res.status}`, data?.message || `Request failed (${res.status}).`,
      res.headers.get('Retry-After'), data)
  }
  return { status: res.status, data, headers: res.headers }
}

export const api = {
  get: (path, opts) => request('GET', path, opts),
  post: (path, json, opts) => request('POST', path, { ...opts, json }),
  put: (path, json, opts) => request('PUT', path, { ...opts, json }),
  del: (path, opts) => request('DELETE', path, opts),
}

export const topicPath = (name) => `/api/topics/${encodeURIComponent(name)}`
export const fileUrl = (topic, id) => `${topicPath(topic)}/files/${encodeURIComponent(id)}`

// uploadFile sends one file with upload progress (fetch can't report upload progress, XHR can).
// fields are sent before the file, as the backend expects.
export function uploadFile(topic, blob, name, fields, onProgress) {
  return new Promise((resolve, reject) => {
    const form = new FormData()
    for (const [k, v] of Object.entries(fields)) form.append(k, v)
    form.append('file', blob, name)
    const xhr = new XMLHttpRequest()
    xhr.open('POST', `${topicPath(topic)}/files`)
    xhr.setRequestHeader('X-Requested-With', 'quick-share')
    xhr.responseType = 'json'
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && onProgress) onProgress(e.loaded / e.total)
    }
    xhr.onload = () => {
      const data = xhr.response
      if (xhr.status >= 200 && xhr.status < 300) resolve(data)
      else reject(new ApiError(xhr.status, data?.error || `http_${xhr.status}`, data?.message || `Upload failed (${xhr.status}).`))
    }
    xhr.onerror = () => reject(new ApiError(0, 'network', 'Upload failed: can’t reach the server.'))
    xhr.send(form)
  })
}
