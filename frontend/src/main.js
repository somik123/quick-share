import { createApp } from 'vue'
import 'bootstrap/dist/css/bootstrap.min.css'
import 'bootstrap-icons/font/bootstrap-icons.css'
import './styles/app.css'
import App from './App.vue'
import { router } from './router.js'
import { applyTheme } from './lib/theme.js'
import { loadConfig } from './lib/config.js'

applyTheme()
loadConfig()
createApp(App).use(router).mount('#app')
