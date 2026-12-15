<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const hostRef = ref<HTMLElement | null>(null)
const loading = ref(true)
const errorMsg = ref('')
let viewEl: any = null

async function loadEpub() {
  loading.value = true
  errorMsg.value = ''
  if (viewEl) {
    try { viewEl.close?.() } catch {}
    viewEl.remove()
    viewEl = null
  }

  try {
    await import('foliate-js/view.js')
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`加载 EPUB 失败 (HTTP ${res.status})`)
    const blob = await res.blob()
    const file = new File([blob], props.meta.filename, { type: 'application/epub+zip' })

    if (!hostRef.value) return
    viewEl = document.createElement('foliate-view')
    viewEl.style.width = '100%'
    viewEl.style.height = '100%'
    hostRef.value.appendChild(viewEl)
    await viewEl.open(file)
    await viewEl.init({ showTextStart: true })
  } catch (err: any) {
    errorMsg.value = err?.message || 'EPUB 电子书加载失败'
  } finally {
    loading.value = false
  }
}

function prevPage() {
  viewEl?.prev?.()
}

function nextPage() {
  viewEl?.next?.()
}

onMounted(loadEpub)
watch(() => props.meta.id, loadEpub)
onBeforeUnmount(() => {
  try { viewEl?.close?.() } catch {}
  viewEl?.remove()
})
</script>

<template>
  <div class="h-full flex flex-col bg-white">
    <div class="h-10 shrink-0 border-b border-slate-200 px-4 flex items-center justify-center gap-4 text-xs">
      <button type="button" class="inline-flex items-center gap-1 px-2.5 py-1 rounded hover:bg-slate-100 cursor-pointer" @click="prevPage">
        <ChevronLeft class="w-4 h-4" />
        <span>上一页</span>
      </button>
      <span class="text-slate-500">EPUB 阅读器</span>
      <button type="button" class="inline-flex items-center gap-1 px-2.5 py-1 rounded hover:bg-slate-100 cursor-pointer" @click="nextPage">
        <span>下一页</span>
        <ChevronRight class="w-4 h-4" />
      </button>
    </div>
    <div class="flex-1 relative min-h-0">
      <div v-if="loading" class="absolute inset-0 flex items-center justify-center text-sm text-slate-500 bg-white z-10">
        正在解析电子书...
      </div>
      <div v-else-if="errorMsg" class="absolute inset-0 flex items-center justify-center text-sm text-red-600 bg-white z-10">
        {{ errorMsg }}
      </div>
      <div ref="hostRef" class="w-full h-full" />
    </div>
  </div>
</template>
