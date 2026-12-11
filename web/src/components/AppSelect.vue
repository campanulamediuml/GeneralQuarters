<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

let seq = 0

// 原生 <select> 的选项列表由系统画（macOS 上是浅灰圆角的系统弹层），CSS 管不到，
// 所以这里用按钮 + 列表自己画一个；菜单挂到 body 下，避免被滚动/裁切容器截断。
const props = defineProps<{
  id?: string
  modelValue: string
  options: { value: string; label: string }[]
  disabled?: boolean
  compact?: boolean
  ariaLabel?: string
  title?: string
}>()
const emit = defineEmits<{ (event: 'update:modelValue', value: string): void }>()

const fallbackId = `app-select-${++seq}`
const controlId = computed(() => props.id || fallbackId)

const open = ref(false)
const activeIndex = ref(0)
const openUpward = ref(false)
const menuStyle = ref<Record<string, string>>({})
const root = ref<HTMLElement | null>(null)
const trigger = ref<HTMLButtonElement | null>(null)
const list = ref<HTMLElement | null>(null)

const selectedIndex = computed(() => props.options.findIndex((option) => option.value === props.modelValue))
const currentLabel = computed(() => (selectedIndex.value >= 0 ? props.options[selectedIndex.value].label : ''))

function updateMenuPosition() {
  const el = trigger.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  if (rect.width === 0 && rect.height === 0) {
    closeMenu(false)
    return
  }
  const gap = props.compact ? 4 : 6
  const minWidth = props.compact ? Math.max(rect.width, 148) : rect.width
  const width = Math.min(minWidth, Math.max(120, window.innerWidth - 16))
  let left = rect.left
  if (left + width > window.innerWidth - 8) {
    left = Math.max(8, window.innerWidth - 8 - width)
  }
  const estimatedHeight = Math.min(264, props.options.length * (props.compact ? 30 : 40) + 12)
  const measuredHeight = list.value?.offsetHeight || estimatedHeight
  const spaceBelow = window.innerHeight - rect.bottom - gap - 8
  const spaceAbove = rect.top - gap - 8
  const upward = spaceBelow < measuredHeight && spaceAbove > spaceBelow
  openUpward.value = upward
  if (upward) {
    menuStyle.value = {
      left: `${Math.round(left)}px`,
      bottom: `${Math.round(window.innerHeight - rect.top + gap)}px`,
      width: `${Math.round(width)}px`,
      maxHeight: `${Math.round(Math.max(96, Math.min(264, spaceAbove)))}px`,
    }
  } else {
    menuStyle.value = {
      left: `${Math.round(left)}px`,
      top: `${Math.round(rect.bottom + gap)}px`,
      width: `${Math.round(width)}px`,
      maxHeight: `${Math.round(Math.max(96, Math.min(264, spaceBelow)))}px`,
    }
  }
}

async function openMenu() {
  if (open.value || props.disabled || props.options.length === 0) return
  activeIndex.value = Math.max(0, selectedIndex.value)
  updateMenuPosition()
  open.value = true
  await nextTick()
  updateMenuPosition()
  list.value?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
}

function closeMenu(focus = true) {
  if (!open.value) return
  open.value = false
  if (focus) trigger.value?.focus()
}

function choose(value: string) {
  if (value !== props.modelValue) emit('update:modelValue', value)
  closeMenu()
}

// 键盘确认会连带触发一次 click；记一个时间窗，把紧随其后的那次 click 吃掉，免得刚关上又被打开。
let suppressClickUntil = 0

function toggle() {
  if (props.disabled) return
  if (performance.now() < suppressClickUntil) {
    suppressClickUntil = 0
    return
  }
  if (open.value) {
    closeMenu(false)
  } else {
    openMenu()
  }
}

function moveActive(step: number) {
  if (props.options.length === 0) return
  activeIndex.value = (activeIndex.value + step + props.options.length) % props.options.length
}

function onKeydown(event: KeyboardEvent) {
  if (props.disabled) return
  switch (event.key) {
    case 'ArrowDown':
      event.preventDefault()
      if (open.value) moveActive(1)
      else openMenu()
      break
    case 'ArrowUp':
      event.preventDefault()
      if (open.value) moveActive(-1)
      else openMenu()
      break
    case 'Home':
      if (!open.value) break
      event.preventDefault()
      activeIndex.value = 0
      break
    case 'End':
      if (!open.value) break
      event.preventDefault()
      activeIndex.value = props.options.length - 1
      break
    case 'Enter':
    case ' ':
      event.preventDefault()
      suppressClickUntil = performance.now() + 300
      if (open.value && props.options[activeIndex.value]) choose(props.options[activeIndex.value].value)
      else openMenu()
      break
    case 'Escape':
      if (!open.value) break
      event.preventDefault()
      suppressClickUntil = performance.now() + 300
      closeMenu()
      break
    case 'Tab':
      if (open.value) closeMenu(false)
      break
  }
}

function onOutsidePointerDown(event: MouseEvent) {
  if (!open.value) return
  const target = event.target as Node | null
  if (target && (root.value?.contains(target) || list.value?.contains(target))) return
  closeMenu(false)
}

function onViewportChange(event: Event) {
  if (!open.value) return
  if (event.type === 'scroll' && list.value && event.target instanceof Node && list.value.contains(event.target)) return
  updateMenuPosition()
}

watch(activeIndex, async () => {
  await nextTick()
  list.value?.querySelector('[data-active="true"]')?.scrollIntoView({ block: 'nearest' })
})

watch(() => props.disabled, (disabled) => {
  if (disabled) closeMenu(false)
})

watch(open, (isOpen) => {
  if (isOpen) {
    window.addEventListener('resize', onViewportChange)
    window.addEventListener('scroll', onViewportChange, true)
  } else {
    window.removeEventListener('resize', onViewportChange)
    window.removeEventListener('scroll', onViewportChange, true)
  }
})

onMounted(() => document.addEventListener('mousedown', onOutsidePointerDown))
onBeforeUnmount(() => {
  document.removeEventListener('mousedown', onOutsidePointerDown)
  window.removeEventListener('resize', onViewportChange)
  window.removeEventListener('scroll', onViewportChange, true)
})
</script>

<template>
  <div ref="root" class="app-select" :class="{ open, compact, disabled }">
    <button
      :id="controlId"
      ref="trigger"
      type="button"
      class="app-select-trigger"
      role="combobox"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-controls="open ? `${controlId}-listbox` : undefined"
      :aria-activedescendant="open ? `${controlId}-option-${activeIndex}` : undefined"
      :aria-label="ariaLabel"
      :title="title || (compact ? currentLabel : undefined)"
      :disabled="disabled"
      @click="toggle"
      @keydown="onKeydown"
    >
      <span class="app-select-value">{{ currentLabel }}</span>
      <svg class="app-select-caret" viewBox="0 0 12 12" aria-hidden="true"><path d="M2.5 4.5 6 8l3.5-3.5" /></svg>
    </button>
    <Teleport to="body">
      <Transition name="app-select-pop">
        <ul
          v-if="open"
          :id="`${controlId}-listbox`"
          ref="list"
          class="app-select-menu"
          :class="{ compact, upward: openUpward }"
          :style="menuStyle"
          role="listbox"
          :aria-labelledby="ariaLabel ? undefined : controlId"
          :aria-label="ariaLabel"
        >
          <li
            v-for="(option, index) in options"
            :id="`${controlId}-option-${index}`"
            :key="option.value"
            class="app-select-option"
            :class="{ selected: option.value === modelValue, active: index === activeIndex }"
            :data-active="index === activeIndex"
            role="option"
            :aria-selected="option.value === modelValue"
            @mousedown.prevent
            @mousemove="activeIndex = index"
            @click="choose(option.value)"
          >
            <span class="app-select-check">✓</span>
            <span>{{ option.label }}</span>
          </li>
        </ul>
      </Transition>
    </Teleport>
  </div>
</template>

<style scoped>
.app-select{position:relative;width:100%}
/* 触发器和旁边的 .text-input 同尺寸同配色，只有右侧多一个下拉箭头。 */
.app-select-trigger{display:flex;align-items:center;justify-content:space-between;gap:12px;width:100%;height:48px;padding:0 14px;background:#0a191e;border:1px solid #355058;border-radius:2px;color:#e1e9e5;font:inherit;text-align:left;cursor:pointer;outline:none;transition:.2s}
.app-select-trigger:hover:not(:disabled){border-color:#4a6a73}
.app-select-trigger:focus-visible,.app-select.open .app-select-trigger{border-color:var(--gold);box-shadow:0 0 0 3px #d7bb7b11}
.app-select-trigger:disabled{opacity:.55;cursor:not-allowed}
.app-select-value{min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.app-select-caret{flex:none;width:12px;height:12px;fill:none;stroke:#91a9aa;stroke-width:1.6;stroke-linecap:round;stroke-linejoin:round;transition:transform .15s}
.app-select.open .app-select-caret{transform:rotate(180deg)}

.app-select.compact .app-select-trigger{gap:3px;height:auto;min-height:20px;padding:2px 4px;background:#173844;border-color:#476d7a;border-radius:0;color:#d5e5e3;line-height:1.25}
.app-select.compact .app-select-trigger:hover:not(:disabled){background:#245365;border-color:#5f8c9b}
.app-select.compact .app-select-caret{width:8px;height:8px}

.app-select-menu{position:fixed;z-index:200;margin:0;padding:6px;overflow:auto;list-style:none;background:#10242a;border:1px solid #3a5a63;border-radius:2px;box-shadow:0 18px 40px #000a}
.app-select-menu.compact{padding:4px;box-shadow:0 12px 28px #000b}
.app-select-option{display:flex;align-items:center;gap:8px;padding:10px 12px;border-radius:2px;color:#c8d8d4;font-size:14px;line-height:1.35;cursor:pointer}
.app-select-menu.compact .app-select-option{gap:6px;padding:6px 8px;font-size:12px}
.app-select-option.active{background:#1b353d}
.app-select-option.selected{color:var(--gold)}
.app-select-check{flex:none;width:12px;color:var(--gold);font-weight:700;opacity:0}
.app-select-option.selected .app-select-check{opacity:1}
.app-select-pop-enter-active,.app-select-pop-leave-active{transition:opacity .12s,transform .12s}
.app-select-pop-enter-from,.app-select-pop-leave-to{opacity:0;transform:translateY(-4px)}
.app-select-menu.upward.app-select-pop-enter-from,.app-select-menu.upward.app-select-pop-leave-to{transform:translateY(4px)}
</style>
