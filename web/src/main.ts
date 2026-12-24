import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import './style.css'

const commandWidth = 1100
const commandHeight = 550
function updateCommandScale() {
  const scale = Math.min(window.innerWidth / commandWidth, window.innerHeight / commandHeight)
  document.documentElement.style.setProperty('--command-ui-scale', String(scale))
}
updateCommandScale()
window.addEventListener('resize', updateCommandScale, { passive: true })

// 剪影路径跟着舰船卡走（content/misc/image/ship/*.png），不再打进前端包；
// 所以这里不再统一预取，进对局后按出现的画面按需加载。

createApp(App).use(router).mount('#app')
