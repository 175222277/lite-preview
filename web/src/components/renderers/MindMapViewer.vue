<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import MindMap from 'simple-mind-map'
import xmind from 'simple-mind-map/src/parse/xmind.js'
import { ZoomIn, ZoomOut, Maximize2 } from 'lucide-vue-next'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const containerRef = ref<HTMLDivElement | null>(null)
const loading = ref(true)
const errorMsg = ref('')
let mindMap: MindMap | null = null

async function loadXmind() {
  loading.value = true
  errorMsg.value = ''
  mindMap?.destroy()
  mindMap = null

  try {
    const res = await fetch(getRawFileUrl(props.meta.id))
    if (!res.ok) throw new Error(`拉取 XMind 失败 (HTTP ${res.status})`)
    const blob = await res.blob()
    const file = new File([blob], props.meta.filename)
    const data = await xmind.parseXmindFile(file)

    loading.value = false
    await new Promise((r) => setTimeout(r, 0))
    if (!containerRef.value) return

    mindMap = new MindMap({
      el: containerRef.value,
      data,
      readonly: true,
    })
  } catch (err: any) {
    errorMsg.value = err?.message || 'XMind 脑图解析失败'
    loading.value = false
  }
}

onMounted(loadXmind)
watch(() => props.meta.id, loadXmind)
onBeforeUnmount(() => {
  mindMap?.destroy()
})
</script>

<template>
  <div class="h-full w-full relative bg-slate-50">
    <div class="absolute right-4 top-4 z-10 flex items-center gap-1 rounded-lg bg-white border border-slate-200 p-1 shadow-sm">
      <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" @click="mindMap?.view.enlarge()">
        <ZoomIn class="w-4 h-4 text-slate-700" />
      </button>
      <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" @click="mindMap?.view.narrow()">
        <ZoomOut class="w-4 h-4 text-slate-700" />
      </button>
      <button type="button" class="p-1.5 rounded hover:bg-slate-100 cursor-pointer" @click="mindMap?.view.fit()">
        <Maximize2 class="w-4 h-4 text-slate-700" />
      </button>
    </div>

    <div v-if="loading" class="h-full flex items-center justify-center text-sm text-slate-500">正在解析 XMind 脑图...</div>
    <div v-else-if="errorMsg" class="h-full flex items-center justify-center text-sm text-red-600">{{ errorMsg }}</div>
    <div v-else ref="containerRef" class="w-full h-full" />
  </div>
</template>
