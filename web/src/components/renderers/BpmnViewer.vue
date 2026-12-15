<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import NavigatedViewer from 'bpmn-js/lib/NavigatedViewer'
import { Maximize2 } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const containerRef = ref<HTMLDivElement | null>(null)
const loading = ref(true)
const errorMsg = ref('')
let viewer: any = null

function fitViewport() {
  try {
    viewer?.get('canvas')?.zoom('fit-viewport')
  } catch {}
}

async function loadBpmn() {
  loading.value = true
  errorMsg.value = ''
  viewer?.destroy()
  viewer = null

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`拉取 BPMN 失败 (HTTP ${res.status})`)
    const xml = await res.text()

    loading.value = false
    await new Promise((r) => setTimeout(r, 0))
    if (!containerRef.value) return

    viewer = new NavigatedViewer({ container: containerRef.value })
    await viewer.importXML(xml)
    fitViewport()
  } catch (err: any) {
    errorMsg.value = err?.message || 'BPMN 流程图渲染失败'
    loading.value = false
  }
}

onMounted(loadBpmn)
watch(() => props.meta.id, loadBpmn)
onBeforeUnmount(() => {
  viewer?.destroy()
})
</script>

<template>
  <div class="h-full w-full relative bg-white">
    <button
      type="button"
      class="absolute right-4 top-4 z-10 inline-flex items-center gap-1 rounded-lg bg-white border border-slate-200 px-2.5 py-1.5 text-xs text-slate-700 shadow-sm hover:bg-slate-50 cursor-pointer"
      @click="fitViewport"
    >
      <Maximize2 class="w-3.5 h-3.5" />
      <span>适配窗口</span>
    </button>

    <div v-if="loading" class="h-full flex items-center justify-center text-sm text-slate-500">正在解析 BPMN 流程图...</div>
    <div v-else-if="errorMsg" class="h-full flex items-center justify-center text-sm text-red-600">{{ errorMsg }}</div>
    <div v-else ref="containerRef" class="w-full h-full" />
  </div>
</template>
