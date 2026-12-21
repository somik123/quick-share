import { ref } from 'vue'
import { api } from './api.js'
import { showToast } from './toast.js'

// Set when an admin request answers 401 (session ended); the admin layout shows the login again.
export const adminExpired = ref(0)

// adminGet / adminSend: API calls for admin pages. Errors are shown as a toast; 401 → login.
export async function adminGet(path) {
  try {
    return (await api.get(path)).data
  } catch (e) {
    if (e.status === 401) adminExpired.value++
    else showToast(e.message, 'error')
    throw e
  }
}

export async function adminSend(method, path, json) {
  try {
    const fn = { POST: api.post, PUT: api.put }[method]
    const res = fn ? await fn(path, json) : await api.del(path)
    return res.data
  } catch (e) {
    if (e.status === 401) adminExpired.value++
    else showToast(e.message, 'error')
    throw e
  }
}
