<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{
  text?: string
}>()

const hostRef = ref<HTMLElement | null>(null)
let overlayEl: HTMLDivElement | null = null
let observer: MutationObserver | null = null

function createWatermarkDataUrl(text: string): string {
  const canvas = document.createElement('canvas')
  canvas.width = 280
  canvas.height = 180
  const ctx = canvas.getContext('2d')
  if (!ctx) return ''
  ctx.clearRect(0, 0, canvas.width, canvas.height)
  ctx.translate(canvas.width / 2, canvas.height / 2)
  ctx.rotate((-28 * Math.PI) / 180)
  ctx.font = '15px system-ui, -apple-system, sans-serif'
  ctx.fillStyle = 'rgba(100, 116, 139, 0.16)'
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(text, 0, 0)
  return canvas.toDataURL('image/png')
}

function mountOverlay() {
  if (!hostRef.value || !props.text?.trim()) return
  const dataUrl = createWatermarkDataUrl(props.text.trim())
  if (!dataUrl) return

  if (overlayEl && overlayEl.parentElement) {
    overlayEl.parentElement.removeChild(overlayEl)
  }

  const div = document.createElement('div')
  div.setAttribute('data-lite-watermark', '1')
  div.style.cssText = [
    'position: fixed',
    'inset: 0',
    'pointer-events: none',
    'z-index: 9999',
    `background-image: url(${dataUrl})`,
    'background-repeat: repeat',
    'opacity: 1',
    'display: block',
    'visibility: visible',
  ].join(' !important; ') + ' !important;'

  hostRef.value.appendChild(div)
  overlayEl = div
}

function setupObserver() {
  observer?.disconnect()
  if (!hostRef.value || !props.text?.trim()) return
  observer = new MutationObserver(() => {
    if (!props.text?.trim()) return
    if (!overlayEl || !hostRef.value?.contains(overlayEl) || overlayEl.style.display === 'none' || overlayEl.style.opacity === '0') {
      mountOverlay()
    }
  })
  observer.observe(hostRef.value, {
    childList: true,
    subtree: true,
    attributes: true,
    attributeFilter: ['style', 'class'],
  })
}

onMounted(() => {
  mountOverlay()
  setupObserver()
})

watch(() => props.text, () => {
  if (!props.text?.trim()) {
    observer?.disconnect()
    if (overlayEl && overlayEl.parentElement) overlayEl.parentElement.removeChild(overlayEl)
    overlayEl = null
    return
  }
  mountOverlay()
  setupObserver()
})

onBeforeUnmount(() => {
  observer?.disconnect()
  if (overlayEl && overlayEl.parentElement) {
    overlayEl.parentElement.removeChild(overlayEl)
  }
})
</script>

<template>
  <div ref="hostRef" class="pointer-events-none" />
</template>
