import { createApp } from 'vue'
import { createPinia } from 'pinia'
import ElementPlus from 'element-plus'
import zhTw from 'element-plus/es/locale/lang/zh-tw'
import 'element-plus/dist/index.css'
import 'element-plus/theme-chalk/dark/css-vars.css'
import './style.css'
import './composables/useTheme'
import App from './App.vue'
import router from './router'

// 部署後舊分頁要的 chunk 已經不存在（404）：重新整理拿新版。
// 每個版本（entry 檔名帶 hash）只重整一次，檔案真的壞掉也不會無限重整
window.addEventListener('vite:preloadError', () => {
  const key = 'preload-reload'
  if (sessionStorage.getItem(key) === import.meta.url) return
  sessionStorage.setItem(key, import.meta.url)
  location.reload()
})

async function start() {
  // Demo 版換成假後端；要在 router 第一次打 /auth/me 之前裝好。正式版這段整個被建置移除
  if (import.meta.env.MODE === 'demo') {
    const [{ installDemo }, { default: http }] = await Promise.all([import('./demo/mock'), import('./api/client')])
    installDemo(http)
  }
  const app = createApp(App)
  app.use(createPinia())
  app.use(router)
  app.use(ElementPlus, { locale: zhTw })
  app.mount('#app')
}
start()
