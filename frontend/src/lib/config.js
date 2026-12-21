import { reactive } from 'vue'
import { api } from './api.js'

// Server settings the UI needs (GET /api/config), loaded once at start.
export const config = reactive({
  loaded: false,
  topic_name_min: 3,
  topic_name_max: 32,
  require_topic_password: false,
  allow_topic_create: true,
  message_max_chars: 50000,
  author_name_max: 32,
  expiry_choices: [5, 60, 1440, 2880, 10080, 43200, 129600, 525960, 5259600],
  expiry_default: 43200,
  max_file_mb: 100,
  max_files_per_message: 20,
  image_resize: true,
  image_max_px: 1024,
  image_jpeg_quality: 85,
  pbkdf2_iterations: 600000,
  poll_fallback_seconds: 30,
  admin_enabled: false,
})

export async function loadConfig() {
  try {
    const { data } = await api.get('/api/config')
    Object.assign(config, data, { loaded: true })
  } catch {
    config.loaded = true // keep the defaults; requests will show their own errors
  }
}
