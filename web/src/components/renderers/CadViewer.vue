<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { AcApDocManager } from '@mlightcad/cad-simple-viewer'
import { getRawFileUrl, type FileMeta } from '@/api/client'

const props = defineProps<{
  meta: FileMeta
}>()

const containerRef = ref<HTMLDivElement | null>(null)
const loading = ref(true)
const errorMsg = ref('')
let docManager: AcApDocManager | undefined

async function initCad() {
  loading.value = true
  errorMsg.value = ''
  if (docManager) {
    try { await docManager.destroy() } catch {}
    docManager = undefined
  }

  try {
    if (!containerRef.value) return
    docManager = AcApDocManager.createInstance({
      container: containerRef.value,
      autoResize: true,
    })
    if (!docManager) {
      throw new Error('CAD 渲染器初始化失败')
    }
    const ok = await docManager.openUrl(getRawFileUrl(props.meta.id))
    if (!ok) {
      throw new Error('未能打开该 CAD 图纸（v1 默认支持 DXF 格式）')
    }
  } catch (err: any) {
    errorMsg.value = err?.message || 'CAD 图纸渲染失败'
  } finally {
    loading.value = false
  }
}

onMounted(initCad)
watch(() => props.meta.id, initCad)
onBeforeUnmount(async () => {
  if (docManager) {
    try { await docManager.destroy() } catch {}
  }
})
</script>

<template>
  <div class="h-full w-full relative bg-slate-950">
    <div v-if="loading" class="absolute inset-0 flex items-center justify-center text-sm text-slate-300 z-10 pointer-events-none">
      正在解析 CAD 图纸...
    </div>
    <div v-if="errorMsg" class="absolute inset-0 flex items-center justify-center text-sm text-red-400 bg-slate-950/90 z-20 p-6 text-center">
      {{ errorMsg }}
    </div>
    <div ref="containerRef" class="w-full h-full" />
  </div>
</template>
