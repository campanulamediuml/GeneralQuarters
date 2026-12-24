import { createApp } from 'vue'
import App from './App.vue'
import { router } from './router'
import './style.css'

const minCommandWidth = 1100
const commandHeight = 550
function updateCommandScale() {
  const viewport = window.visualViewport
  const viewportWidth = viewport?.width || window.innerWidth
  const viewportHeight = viewport?.height || window.innerHeight
  const coarsePointer = window.matchMedia('(pointer: coarse)').matches
  const sideInset = coarsePointer && viewportWidth > viewportHeight ? Math.max(0, window.screen.width - window.innerWidth) : 0
  const navigationOnLeft = (window.screen.orientation?.angle || 0) === 270
  const availableWidth = Math.max(1, viewportWidth - sideInset)
  const scale = Math.min(availableWidth / minCommandWidth, viewportHeight / commandHeight)
  const commandWidth = Math.max(minCommandWidth, availableWidth / scale)
  document.documentElement.style.setProperty('--command-ui-scale', String(scale))
  document.documentElement.style.setProperty('--command-ui-width', `${commandWidth}px`)
  document.documentElement.style.setProperty('--command-side-inset-left', `${navigationOnLeft ? 0 : sideInset}px`)
  document.documentElement.style.setProperty('--command-side-inset-right', `${navigationOnLeft ? sideInset : 0}px`)
}
updateCommandScale()
window.addEventListener('resize', updateCommandScale, { passive: true })
window.addEventListener('orientationchange', updateCommandScale, { passive: true })
document.addEventListener('fullscreenchange', updateCommandScale)
window.visualViewport?.addEventListener('resize', updateCommandScale, { passive: true })

// 剪影路径跟着舰船卡走（content/misc/image/ship/*.png），不再打进前端包；
// 所以这里不再统一预取，进对局后按出现的画面按需加载。

createApp(App).use(router).mount('#app')
